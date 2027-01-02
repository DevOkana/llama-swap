package router

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
	"github.com/stretchr/testify/require"
)

type handoverRig struct {
	*testing.T
	conf     config.Config
	launches string
}

// newHandoverRig configures "a" and "b", which each need a whole GPU.
func newHandoverRig(t *testing.T) *handoverRig {
	f := newFakeLlamaServer(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(upstream.Close)
	h := &handoverRig{T: t, launches: filepath.Join(t.TempDir(), "launches.txt")}
	f.writeScript(t, fmt.Sprintf("printf '%%s\\n' \"$*\" >> %q\nwhile :; do sleep 1; done\n", h.launches))
	model := config.ModelConfig{Placement: &config.ModelPlacement{SingleMiB: 20000}}
	h.conf = placementConf(f, upstream.URL, model)
	m := h.conf.Models["m"]
	h.conf.Models = map[string]config.ModelConfig{}
	for _, id := range []string{"a", "b"} {
		m.Cmd = fmt.Sprintf("%q -m %s.gguf", f.bin, id)
		h.conf.Models[id] = m
	}
	return h
}

func (h *handoverRig) edited(id string, edit func(*config.ModelConfig)) config.Config {
	conf := h.conf
	conf.Models = maps.Clone(conf.Models)
	m := conf.Models[id]
	placement := *m.Placement
	m.Placement = &placement
	edit(&m)
	conf.Models[id] = m
	return conf
}

func (h *handoverRig) serve(r *Capacity, model string) {
	h.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, newRequest(model))
	require.Equal(h, http.StatusOK, w.Code)
}

// requireLaunches waits for the count: the fake upstream answers before the
// script it stands for has written its line.
func (h *handoverRig) requireLaunches(want int, msg ...any) {
	h.Helper()
	require.Eventually(h, func() bool { return len(fileLines(h.T, h.launches)) >= want }, 5*time.Second, 5*time.Millisecond, msg...)
	require.Len(h, fileLines(h.T, h.launches), want, msg...)
}

func (h *handoverRig) replace(old *Capacity, conf config.Config) (*Capacity, []string) {
	h.Helper()
	r, err := NewCapacityReplacing(conf, newPlacementLogs(h.T), nil, old)
	require.NoError(h, err)
	h.Cleanup(func() { _ = r.Shutdown(time.Second) })
	kept, err := r.TakeOver(old)
	require.NoError(h, err)
	require.NoError(h, old.Shutdown(time.Second))
	return r, kept
}

func pidOf(r *Capacity, id string) int {
	return r.processes[id].(*process.ProcessCommand).CurrentPID()
}

func TestRouterHandover_KeepsUnchangedModelLoaded(t *testing.T) {
	h := newHandoverRig(t)
	old := newPlacementCapacity(t, h.conf)
	h.serve(old, "a")
	h.serve(old, "b")
	h.requireLaunches(2)
	a, b := pidOf(old, "a"), pidOf(old, "b")

	conf := h.edited("b", func(m *config.ModelConfig) { m.Cmd += " -c 4096" })
	require.Equal(t, []string{"b"}, old.ReloadStops(conf))
	r, kept := h.replace(old, conf)
	require.Equal(t, []string{"a"}, kept)
	require.Equal(t, a, pidOf(r, "a"))
	require.Equal(t, map[string]process.ProcessState{"a": process.StateReady}, r.RunningModels())

	h.serve(r, "a")
	h.requireLaunches(2, "a was started again")
	h.serve(r, "b")
	require.Equal(t, a, pidOf(r, "a"), "b must use the GPU a leaves free")
	require.NotEqual(t, b, pidOf(r, "b"))

	// The kept process still belongs to somebody: unload and shutdown reach it.
	r.Unload(time.Second, "a")
	require.Zero(t, pidOf(r, "a"))
	h.serve(r, "a")
	require.NoError(t, r.Shutdown(time.Second))
	require.Zero(t, pidOf(r, "a"))
	require.Equal(t, process.StateShutdown, waitState(t, r, "a"))
}

func waitState(t *testing.T, r *Capacity, id string) process.ProcessState {
	t.Helper()
	require.Eventually(t, func() bool { return r.processes[id].State() == process.StateShutdown }, 2*time.Second, 5*time.Millisecond)
	return r.processes[id].State()
}

func TestRouterHandover_SurvivesSeveralReloads(t *testing.T) {
	h := newHandoverRig(t)
	r := newPlacementCapacity(t, h.conf)
	h.serve(r, "a")
	pid := pidOf(r, "a")
	for i := range 3 {
		var kept []string
		r, kept = h.replace(r, h.edited("b", func(m *config.ModelConfig) { m.Cmd += fmt.Sprintf(" -c %d", i+1) }))
		require.Equal(t, []string{"a"}, kept)
		h.serve(r, "b")
		h.requireLaunches(i + 2)
	}
	require.Equal(t, pid, pidOf(r, "a"))
}

func TestRouterHandover_ReloadStops(t *testing.T) {
	h := newHandoverRig(t)
	old := newPlacementCapacity(t, h.conf)
	h.serve(old, "a")
	for name, tc := range map[string]struct {
		conf  config.Config
		stops []string
	}{
		"same": {h.conf, nil},
		"name, aliases, ttl and memory": {h.edited("a", func(m *config.ModelConfig) {
			m.Name, m.Aliases, m.UnloadAfter, m.Placement.SingleMiB = "A", []string{"x"}, 60, 19000
		}), nil},
		"command":         {h.edited("a", func(m *config.ModelConfig) { m.Cmd += " -c 1" }), []string{"a"}},
		"environment":     {h.edited("a", func(m *config.ModelConfig) { m.Env = []string{"FOO=1"} }), []string{"a"}},
		"contexts in RAM": {h.edited("a", func(m *config.ModelConfig) { m.Placement.ContextsInRAM = true }), []string{"a"}},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, tc.stops, old.ReloadStops(tc.conf)) })
	}

	removed := h.conf
	removed.Models = map[string]config.ModelConfig{"b": h.conf.Models["b"]}
	require.Equal(t, []string{"a"}, old.ReloadStops(removed))

	swapped := h.conf
	gpus := placementTestGPUs()
	placement := *h.conf.Routing.Router.Settings.Capacity.Placement
	placement.GPUs = []config.PlacementGPU{gpus[1], gpus[0]}
	swapped.Routing.Router.Settings.Capacity = &config.CapacityConfig{Placement: &placement}
	require.Equal(t, []string{"a"}, old.ReloadStops(swapped))

	group := h.conf
	group.Routing.Router.Use = "group"
	require.Equal(t, []string{"a"}, old.ReloadStops(group))
}

func TestRouterHandover_StopsModelStillServing(t *testing.T) {
	h := newHandoverRig(t)
	primary := newGatedUpstream(t)
	m := h.conf.Models["a"]
	m.Proxy = primary.server.URL
	h.conf.Models["a"] = m
	old := newPlacementCapacity(t, h.conf)
	done := serveAsync(old, "a")
	waitString(t, primary.started, "a serving")
	r, kept := h.replace(old, h.conf)
	require.Empty(t, kept)
	require.Zero(t, pidOf(r, "a"))
	primary.unblock()
	waitCode(t, done, "a")
	h.serve(r, "a")
}

func TestRouterHandover_KeepsReservation(t *testing.T) {
	h := newHandoverRig(t)
	old := newPlacementCapacity(t, h.conf)
	h.serve(old, "a")
	r, _ := h.replace(old, h.conf)
	before := r.expectedPlacementMemory()
	require.Equal(t, int64(20000)<<20, before["a"][testGPU0]+before["a"][testGPU1])
	var used int64
	require.NoError(t, r.runControl(t.Context(), func() {
		status, err := r.schedule.(*scheduler.FIFO).PlacementStatus()
		require.NoError(t, err)
		for _, gpu := range status.GPUs {
			used += *gpu.Used
		}
	}))
	require.Equal(t, int64(20000)<<20, used)
}
