package router

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/hw"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
	"github.com/stretchr/testify/require"
)

const driverTestGPU = "GPU-11111111-1111-1111-1111-111111111111"

func TestPlacementDriver_UsesDriverCapacityAndSubtractsOwnMemory(t *testing.T) {
	base := func() []scheduler.GPU {
		return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24576 * (1 << 20), AutoCapacity: true}}
	}
	query := func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		return []hw.NvidiaPlacementGPU{{UUID: driverTestGPU, TotalMiB: 24576, ReservedMiB: 512, UsedMiB: 12000, SampledAt: time.Now(), Processes: []hw.NvidiaPlacementProcess{{PID: 71, UsedMiB: 5000}, {PID: 92, UsedMiB: 3000}}}}, nil
	}
	got := placementGPUsWithDriver(base, query, func() map[int]string { return map[int]string{71: "m"} }, nil)()[0]
	require.Equal(t, int64(24064)*(1<<20), got.Capacity)
	require.Equal(t, int64(7000)*(1<<20), got.External)
	require.True(t, got.MemoryFresh)
	require.False(t, got.Offline)
}

func TestPlacementDriver_AttributesUnmatchedComputeMemoryToExpectedInstances(t *testing.T) {
	source := &placementDriverSource{
		base: func() []scheduler.GPU {
			return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24576 * placementBytesPerMiB, AutoCapacity: true}}
		},
		query: func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
			return []hw.NvidiaPlacementGPU{{
				UUID: driverTestGPU, TotalMiB: 24576, ReservedMiB: 512, UsedMiB: 24464, SampledAt: time.Now(),
				Processes: []hw.NvidiaPlacementProcess{{PID: 2370453, UsedMiB: 24464}},
			}}, nil
		},
		instanceIDs: func() map[int]string { return map[int]string{70582: "m"} },
		expectedMemory: func() map[string]map[string]int64 {
			return map[string]map[string]int64{"m": {driverTestGPU: 23859 * placementBytesPerMiB}}
		},
	}
	require.NoError(t, source.refresh(context.Background()))

	got := source.GPUs()[0]
	require.Equal(t, int64(605)*placementBytesPerMiB, got.External)
	require.True(t, got.MemoryFresh)
	require.Empty(t, source.InstanceMemory(), "host namespace PID must not be treated as a container process")
}

func TestPlacementDriver_DoesNotBlockOrWarnBeforeFirstSample(t *testing.T) {
	warnings := 0
	source := &placementDriverSource{
		base: func() []scheduler.GPU {
			return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24000 * placementBytesPerMiB}}
		},
		warnf: func(string, ...any) {
			warnings++
		},
	}

	got := source.GPUs()[0]
	require.False(t, got.Suspect)
	require.False(t, got.MemoryFresh)
	require.Zero(t, warnings)
}

func TestPlacementDriver_BlocksFailedOrMissingGPUAndRecovers(t *testing.T) {
	base := func() []scheduler.GPU { return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24000 * (1 << 20)}} }
	failed := true
	query := func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		if failed {
			return nil, errors.New("Xid 79")
		}
		return []hw.NvidiaPlacementGPU{{UUID: driverTestGPU, TotalMiB: 24576, UsedMiB: 1000, SampledAt: time.Now()}}, nil
	}
	snapshot := placementGPUsWithDriver(base, query, func() map[int]string { return map[int]string{} }, nil)
	first := snapshot()[0]
	require.True(t, first.Suspect)
	require.Contains(t, first.UnavailableReason, "Xid 79")
	failed = false
	recovered := snapshot()[0]
	require.False(t, recovered.Suspect)
	require.True(t, recovered.MemoryFresh)
	require.Empty(t, recovered.UnavailableReason)
}

func TestPlacementDriver_RejectsStaleMemorySample(t *testing.T) {
	base := func() []scheduler.GPU { return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24000 * (1 << 20)}} }
	query := func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		return []hw.NvidiaPlacementGPU{{UUID: driverTestGPU, TotalMiB: 24576, UsedMiB: 0, SampledAt: time.Now().Add(-time.Minute)}}, nil
	}
	got := placementGPUsWithDriver(base, query, func() map[int]string { return nil }, nil)()[0]
	require.True(t, got.Suspect)
	require.False(t, got.MemoryFresh)
	require.Equal(t, "driver memory sample is stale", got.UnavailableReason)
}

func TestPlacementDriver_SharedMemoryDeviceKeepsExplicitBudget(t *testing.T) {
	now := time.Now()
	makeSource := func(auto bool) *placementDriverSource {
		return &placementDriverSource{
			base: func() []scheduler.GPU {
				return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 16000 * placementBytesPerMiB, External: 100 * placementBytesPerMiB, AutoCapacity: auto}}
			},
			query: func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
				return []hw.NvidiaPlacementGPU{{UUID: driverTestGPU, MemoryUnavailable: true, SampledAt: now}}, nil
			},
		}
	}

	explicit := makeSource(false)
	require.NoError(t, explicit.refresh(context.Background()))
	got := explicit.GPUs()[0]
	require.False(t, got.Suspect)
	require.False(t, got.MemoryFresh)
	require.Equal(t, int64(16000)*placementBytesPerMiB, got.Capacity)
	require.Equal(t, int64(100)*placementBytesPerMiB, got.External)

	automatic := makeSource(true)
	require.NoError(t, automatic.refresh(context.Background()))
	got = automatic.GPUs()[0]
	require.True(t, got.Suspect)
	require.Contains(t, got.UnavailableReason, "automatic capacity")
}

func TestPlacementDriver_LostCardDoesNotHideHealthySibling(t *testing.T) {
	other := "GPU-22222222-2222-2222-2222-222222222222"
	base := func() []scheduler.GPU {
		return []scheduler.GPU{{UUID: driverTestGPU, Capacity: 24000 * (1 << 20)}, {UUID: other, Capacity: 24000 * (1 << 20)}}
	}
	query := func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		return []hw.NvidiaPlacementGPU{
			{UUID: driverTestGPU, Err: "Xid 79"},
			{UUID: other, TotalMiB: 24576, UsedMiB: 500, SampledAt: time.Now()},
		}, nil
	}
	got := placementGPUsWithDriver(base, query, func() map[int]string { return nil }, nil)()
	require.True(t, got[0].Suspect)
	require.Contains(t, got[0].UnavailableReason, "Xid 79")
	require.False(t, got[1].Offline)
	require.True(t, got[1].MemoryFresh)
}

func TestPlacementSlots_UsesLlamaParallelFlag(t *testing.T) {
	require.Equal(t, 2, placementSlots(config.ModelConfig{Cmd: "llama-server -np 2", ConcurrencyLimit: 10}))
	require.Equal(t, 3, placementSlots(config.ModelConfig{Cmd: "llama-server --parallel=3", ConcurrencyLimit: 10}))
	require.Equal(t, 2, placementSlots(config.ModelConfig{Cmd: "llama-server -np 1 -np 2", ConcurrencyLimit: 10}))
	require.Equal(t, 2, placementSlots(config.ModelConfig{Cmd: "llama-server --parallel=3 -np 2", ConcurrencyLimit: 10}))
}

func TestPlacementDriver_SlowFirstSampleDoesNotBlockPlacement(t *testing.T) {
	models := map[string]config.ModelConfig{"forced": {Placement: &config.ModelPlacement{SingleMiB: testPlacementDemandMiB}}}
	r, processes := newControlledPlacementCapacity(t, models, 2, testPlacementCapacityMiB)
	p := processes["forced"]
	r.driverSource.query = func(ctx context.Context, _ []string) ([]hw.NvidiaPlacementGPU, error) {
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []hw.NvidiaPlacementGPU{
			{UUID: testGPU0, Err: "Xid 79"},
			{UUID: testGPU1, TotalMiB: testPlacementCapacityMiB, UsedMiB: 0, SampledAt: time.Now()},
		}, nil
	}
	r.driverSource.Start(r.shutdownCtx, func() { r.handleGPUInventoryChange() })

	done := servePlacementAsync(r, newRequest("forced"))
	select {
	case result := <-done:
		t.Fatalf("request returned HTTP %d before the placement was ready", result.code)
	case plan := <-p.placements:
		require.Equal(t, []string{testGPU0}, plan.UUIDs)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("placement blocked while waiting for the first driver sample")
	}
	p.markReady()
	require.Equal(t, http.StatusOK, waitPlacementHTTP(t, done).code)
}

func TestPlacementSlots_ExplicitSources(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		env  []string
		want int
	}{
		{"llama-server -np 1 -np 2", nil, 2},
		{"llama-server --parallel=2", nil, 2},
		{"llama-server", []string{"LLAMA_ARG_N_PARALLEL=3"}, 3},
		{"llama-server -np 2", []string{"LLAMA_ARG_N_PARALLEL=3"}, 2},
		{"llama-server -np -1", []string{"LLAMA_ARG_N_PARALLEL=3"}, 0},
		{"llama-server", nil, 0},
	} {
		require.Equal(t, tc.want, placementSlots(config.ModelConfig{Cmd: tc.cmd, Env: tc.env, ConcurrencyLimit: 10}), tc.cmd)
	}
}

func TestPlacementSlots_DirectServerDetection(t *testing.T) {
	require.True(t, placementIsLlamaServer(config.ModelConfig{Cmd: "/usr/bin/llama-server --port 8080"}))
	require.False(t, placementIsLlamaServer(config.ModelConfig{Cmd: "sd-server --port 8080"}))
	require.False(t, placementIsLlamaServer(config.ModelConfig{Cmd: ""}))
}

func TestPlacementDriver_TelemetryFailureDoesNotBlockReadyInstance(t *testing.T) {
	models := map[string]config.ModelConfig{"m": {Placement: &config.ModelPlacement{SingleMiB: testPlacementDemandMiB}}}
	r, processes := newControlledPlacementCapacity(t, models, 2, testPlacementCapacityMiB)
	p := processes["m"]

	done := servePlacementAsync(r, newRequest("m"))
	plan := <-p.placements
	p.markReady()
	require.Equal(t, http.StatusOK, waitPlacementHTTP(t, done).code)

	r.driverSource.query = func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		return nil, errors.New("driver query timed out")
	}
	require.Error(t, r.driverSource.refresh(context.Background()))
	r.driverSource.started.Store(true)
	for _, gpu := range r.driverSource.GPUs() {
		require.True(t, gpu.Suspect, "telemetry failure must still block new allocations")
	}
	r.handleGPUInventoryChange()

	done = servePlacementAsync(r, newRequest("m"))
	select {
	case again := <-p.placements:
		t.Fatalf("ready instance on %v was reloaded on %v after a telemetry failure", plan.UUIDs, again.UUIDs)
	case result := <-done:
		require.Equal(t, http.StatusOK, result.code)
	case <-time.After(2 * time.Second):
		t.Fatal("telemetry failure blocked a healthy ready instance")
	}
}

func TestPlacementDriver_UnmatchedMemoryNeverHidesOrDoubleCountsPressure(t *testing.T) {
	for _, tc := range []struct{ used, mapped, expected int64 }{
		{used: 20000, mapped: 0, expected: 23000},
		{used: 20000, mapped: 0, expected: 9000},
		{used: 20000, mapped: 0, expected: 20000},
		{used: 20000, mapped: 8000, expected: 12000},
		{used: 20000, mapped: 8000, expected: 6000},
		{used: 0, mapped: 0, expected: 5000},
	} {
		external := unmatchedDriverMemoryMiB(tc.used, tc.mapped, tc.expected)
		require.GreaterOrEqual(t, external, int64(0))
		ownDeducted := max(tc.expected, tc.mapped)
		require.GreaterOrEqual(t, external+ownDeducted, tc.used, "pressure hidden: %+v", tc)
		if tc.expected >= tc.mapped && tc.expected <= tc.used {
			require.Equal(t, tc.used, external+ownDeducted, "pressure counted twice: %+v", tc)
		}
	}
}

func TestPlacementDriver_KeepsRecentSampleOnTimeout(t *testing.T) {
	device := hw.NvidiaPlacementGPU{UUID: driverTestGPU, UsedMiB: 500, SampledAt: time.Now(),
		Processes: []hw.NvidiaPlacementProcess{{PID: 71, UsedMiB: 300}}}
	var err error
	source := &placementDriverSource{
		base: func() []scheduler.GPU { return []scheduler.GPU{{UUID: driverTestGPU}} },
		query: func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
			return []hw.NvidiaPlacementGPU{device}, err
		},
		instanceIDs: func() map[int]string { return map[int]string{71: "m"} },
	}
	ctx := context.Background()
	require.NoError(t, source.refresh(ctx))
	before := source.GPUs()
	memory := source.InstanceMemory()
	err = context.DeadlineExceeded
	require.ErrorIs(t, source.refresh(ctx), err)
	require.Equal(t, before, source.GPUs())
	require.Equal(t, memory, source.InstanceMemory())
	require.Equal(t, device.SampledAt, source.observed[driverTestGPU].SampledAt)
	device.SampledAt = time.Now().Add(-placementDriverMaxAge)
	source.observed[driverTestGPU] = device
	require.True(t, source.GPUs()[0].Suspect)
	require.Empty(t, source.InstanceMemory())
}

func TestPlacementDriver_StoppedInstanceIsNotExternalUntilNextSample(t *testing.T) {
	used := int64(21000)
	expected := map[string]map[string]int64{"m": {driverTestGPU: 20000 * placementBytesPerMiB}}
	source := &placementDriverSource{
		base: func() []scheduler.GPU { return []scheduler.GPU{{UUID: driverTestGPU}} },
		query: func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
			return []hw.NvidiaPlacementGPU{{UUID: driverTestGPU, UsedMiB: used, SampledAt: time.Now()}}, nil
		},
		expectedMemory: func() map[string]map[string]int64 { return expected },
	}
	require.NoError(t, source.refresh(context.Background()))
	require.Equal(t, 1000*placementBytesPerMiB, source.GPUs()[0].External)

	expected = nil
	require.Equal(t, 1000*placementBytesPerMiB, source.GPUs()[0].External, "the reading is older than the stop")

	used = 1000
	require.NoError(t, source.refresh(context.Background()))
	require.Equal(t, 1000*placementBytesPerMiB, source.GPUs()[0].External)

	used = 21000
	require.NoError(t, source.refresh(context.Background()))
	require.Equal(t, 21000*placementBytesPerMiB, source.GPUs()[0].External, "memory still used after a new reading is external")
}
