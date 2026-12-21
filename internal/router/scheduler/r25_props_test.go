package scheduler

import (
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/process"
)

func TestFIFO_VerifiedSlotsAtReady(t *testing.T) {
	for _, tc := range []struct{ configured, verified, active int }{{2, 4, 4}, {4, 2, 2}, {2, 0, 2}} {
		f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
		m := replicaModel(10*placementGiB, 0)
		m.Slots = tc.configured
		m.LlamaServer = true
		s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
		for i := 0; i < 5; i++ {
			s.OnRequest(reqCh("m"))
		}
		start := f.starts[0]
		f.setState("m", process.StateReady)
		s.OnSwapDone(SwapDone{ModelID: "m", Generation: start.generation, Slots: tc.verified})
		if got := s.inFlight["m"]; got != tc.active {
			t.Fatalf("configured=%d verified=%d active=%d want %d", tc.configured, tc.verified, got, tc.active)
		}
		status, err := s.PlacementStatus()
		if err != nil {
			t.Fatal(err)
		}
		source := "config"
		if tc.verified > 0 {
			source = "backend"
		}
		if len(status.Instances) != 1 || status.Instances[0].Slots != tc.active || status.Instances[0].SlotsSource != source {
			t.Fatalf("status=%+v", status.Instances)
		}
	}
}

func TestFIFO_VerifiedSlotsLateAndStale(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	f.stopConfirms = true
	m := replicaModel(10*placementGiB, 0)
	m.Slots = 2
	m.LlamaServer = true
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	for i := 0; i < 4; i++ {
		s.OnRequest(reqCh("m"))
	}
	first := f.starts[0].generation
	completeReplicaLoad(t, s, f, "m")
	if s.inFlight["m"] != 2 {
		t.Fatal("expected initial capacity 2")
	}
	s.OnInstanceCapacity("m", first, 4)
	if s.inFlight["m"] != 4 || len(s.queued) != 0 {
		t.Fatalf("queue not drained: %v", s.inFlight)
	}
	s.OnUnload([]string{"m"}, time.Second)
	s.OnRequest(reqCh("m"))
	second := f.starts[len(f.starts)-1].generation
	completeReplicaLoad(t, s, f, "m")
	s.OnInstanceCapacity("m", first, 9)
	if first == second || s.instanceCapacity("m", "m") != 2 {
		t.Fatalf("stale capacity accepted: first %d second %d cap %d", first, second, s.instanceCapacity("m", "m"))
	}
}

func TestFIFO_VerifiedSlotsArriveDuringLoad(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	m := replicaModel(10*placementGiB, 0)
	m.Slots = 2
	m.LlamaServer = true
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	for i := 0; i < 4; i++ {
		s.OnRequest(reqCh("m"))
	}
	generation := f.starts[0].generation
	s.OnInstanceCapacity("m", generation, 4)
	if s.placement.residents["m"].verifiedSlots != 0 {
		t.Fatal("published before ready")
	}
	completeReplicaLoad(t, s, f, "m")
	if s.inFlight["m"] != 4 || s.placement.residents["m"].verifiedSlots != 4 {
		t.Fatalf("lost early detection: active=%d", s.inFlight["m"])
	}
}

func TestFIFO_AsyncDiscoveryConservativeUntilResolved(t *testing.T) {
	for _, slots := range []int{2, 0} {
		f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
		m := replicaModel(10*placementGiB, 0)
		m.Slots = 4
		m.LlamaServer = true
		m.AwaitBackend = true
		s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
		for i := 0; i < 4; i++ {
			s.OnRequest(reqCh("m"))
		}
		generation := f.starts[0].generation
		completeReplicaLoad(t, s, f, "m")
		if s.inFlight["m"] != 1 {
			t.Fatalf("before detection active=%d", s.inFlight["m"])
		}
		s.OnInstanceCapacity("m", generation, slots)
		want := slots
		if want == 0 {
			want = 4
		}
		if s.inFlight["m"] != want {
			t.Fatalf("after detection active=%d want %d", s.inFlight["m"], want)
		}
	}
}
