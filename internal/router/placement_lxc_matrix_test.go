package router

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/hw"
	"github.com/stretchr/testify/require"
)

func TestPlacementDriver_UnmatchedHostPIDKeepsReadyInstanceServing(t *testing.T) {
	r, processes := newControlledPlacementCapacity(t, map[string]config.ModelConfig{"m": {Placement: &config.ModelPlacement{SingleMiB: testPlacementDemandMiB}}}, 2, testPlacementCapacityMiB)
	p := processes["m"]
	done := servePlacementAsync(r, newRequest("m"))
	plan := <-p.placements
	p.markReady()
	require.Equal(t, http.StatusOK, waitPlacementHTTP(t, done).code)
	r.driverSource.instanceIDs = func() map[int]string { return map[int]string{100: "m"} }
	r.driverSource.query = func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error) {
		return []hw.NvidiaPlacementGPU{{UUID: plan.UUIDs[0], TotalMiB: testPlacementCapacityMiB, UsedMiB: testPlacementDemandMiB, SampledAt: time.Now(), Processes: []hw.NvidiaPlacementProcess{{PID: 200, UsedMiB: testPlacementDemandMiB}}}}, nil
	}
	require.NoError(t, r.driverSource.refresh(context.Background()))
	r.driverSource.started.Store(true)
	require.Empty(t, r.driverSource.InstanceMemory(), "unmatched host PID must not be assigned to container PID")
	done = servePlacementAsync(r, newRequest("m"))
	select {
	case again := <-p.placements:
		t.Fatalf("ready instance reloaded on %v", again.UUIDs)
	case result := <-done:
		require.Equal(t, http.StatusOK, result.code)
	case <-time.After(2 * time.Second):
		t.Fatal("healthy instance blocked by unmatched PID")
	}
}
