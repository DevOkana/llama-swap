package server

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/store/sqlite"
	"github.com/stretchr/testify/require"
)

// TestServer_LoadTogether uses real processes: main (10) is grouped with a,
// big and b in a budget of 20 that already holds other (4), so only a and b fit.
func TestServer_LoadTogether(t *testing.T) {
	name := fmt.Sprintf("simple-responder_%s_%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		name = "simple-responder.exe"
	}
	binary, err := filepath.Abs(filepath.Join("..", "..", "build", name))
	require.NoError(t, err)
	if _, err := os.Stat(binary); os.IsNotExist(err) {
		t.Skip("run make simple-responder to test real processes")
	}
	st, err := sqlite.New("", "")
	require.NoError(t, err)
	defer st.Close()

	var models strings.Builder
	for _, m := range []struct {
		id    string
		ram   int
		extra string
	}{
		{"main", 10, ""},
		{"a", 3, ""},
		{"big", 8, ""},
		{"b", 3, ""},
		{"other", 4, ""},
	} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := listener.Addr().(*net.TCPAddr).Port
		require.NoError(t, listener.Close())
		fmt.Fprintf(&models, "  %s:\n    cmd: '\"%s\" -port %d -silent'\n    proxy: http://127.0.0.1:%d\n    capacities: {ram: %d}\n    %s\n", m.id, filepath.ToSlash(binary), port, port, m.ram, m.extra)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader("routing:\n  router:\n    use: capacity\n    settings:\n      capacity:\n        pools: {ram: 20}\n      groups:\n        g: {swap: false, loadTogether: true, members: [main, a, big, b]}\nmodels:\n" + models.String()))
	require.NoError(t, err)
	s, err := New(cfg, logmon.NewGroup(io.Discard, true, true, true), nil, st, BuildInfo{}, nil, nil, nil)
	require.NoError(t, err)
	defer s.Shutdown(3 * time.Second)

	request := func(id string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":%q,"messages":[]}`, id)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	request("other")
	require.Len(t, s.local.RunningModels(), 1, "a model outside the group loads alone")
	since := s.local.RunningStatus()["other"].ReadySince

	request("main")
	want := map[string]process.ProcessState{"other": process.StateReady, "main": process.StateReady, "a": process.StateReady, "b": process.StateReady}
	require.Eventually(t, func() bool { return len(s.local.RunningModels()) == len(want) }, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return s.local.RunningModels()["b"] == process.StateReady }, 5*time.Second, 10*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	require.Equal(t, want, s.local.RunningModels())
	noRoom := map[string]string{}
	for _, model := range s.modelStatus() {
		if model.NoRoomWith != "" {
			noRoom[model.Id] = model.NoRoomWith
		}
	}
	require.Equal(t, map[string]string{"big": "main"}, noRoom)
	require.Equal(t, since, s.local.RunningStatus()["other"].ReadySince, "nothing may be unloaded for a companion")

	s.local.Unload(time.Second, "a")
	require.Empty(t, s.companions.noRoomWith("a", s.local.RunningStatus()))
	request("main")
	time.Sleep(200 * time.Millisecond)
	require.NotContains(t, s.local.RunningModels(), "a", "a model that was already loaded does not bring its companions back")

	// Every member brings the rest, not only the first one.
	s.local.Unload(time.Second, "main", "b")
	request("b")
	require.Eventually(t, func() bool {
		running := s.local.RunningModels()
		return running["main"] == process.StateReady && running["a"] == process.StateReady
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, []string{"main", "a", "big"}, s.companionsOf("b"))
	require.Equal(t, since, s.local.RunningStatus()["other"].ReadySince)
}
