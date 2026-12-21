package scheduler

import (
	"testing"
)

func TestFIFO_PhysicalCapacity(t *testing.T) {
	for _, replicas := range []int{1, 2} {
		t.Run(map[int]string{1: "single", 2: "replicas"}[replicas], func(t *testing.T) {
			f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
			model := replicaModel(10*placementGiB, replicas)
			model.Slots = 2
			s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": model}, nil, 10)
			for i := 0; i < 5; i++ {
				s.OnRequest(reqCh("m"))
			}
			completeReplicaLoad(t, s, f, "m")
			if replicas == 2 && len(f.starts) > 1 {
				completeReplicaLoad(t, s, f, ReplicaKey("m"))
			}
			seen := make(map[chan HandlerResp]bool)
			for _, grant := range f.grants {
				if seen[grant.req.Respond] {
					t.Fatal("request granted more than once")
				}
				seen[grant.req.Respond] = true
			}
			for _, waiting := range s.queued {
				if seen[waiting.Respond] {
					t.Fatal("request both granted and queued")
				}
				seen[waiting.Respond] = true
			}
			if len(seen) != 5 {
				t.Fatalf("accounted requests=%d, want 5", len(seen))
			}
			if s.inFlight["m"] != 2 {
				t.Fatalf("primary active=%d, want 2", s.inFlight["m"])
			}
			if replicas == 1 && len(s.queued) != 3 {
				t.Fatalf("queued=%d, want 3", len(s.queued))
			}
			if replicas == 2 && (s.inFlight[ReplicaKey("m")] != 2 || len(s.queued) != 1) {
				t.Fatalf("replica active=%d queue=%d starts=%v", s.inFlight[ReplicaKey("m")], len(s.queued), f.starts)
			}
		})
	}
}

func TestFIFO_UnknownPhysicalCapacity(t *testing.T) {
	for _, tc := range []struct {
		name               string
		llama              bool
		slots, limit, want int
	}{
		{"llama unknown", true, 0, 10, 1},
		{"other backend", false, 0, 10, 10},
		{"known", true, 2, 10, 2},
		{"administrative cap", true, 5, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
			m := replicaModel(10*placementGiB, 0)
			m.Slots = tc.slots
			m.LlamaServer = tc.llama
			s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, tc.limit)
			if got := s.instanceCapacity("m", "m"); got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
}

func TestFIFO_PhysicalCapacityOccupiedGPU(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	m := replicaModel(10*placementGiB, 2)
	m.Slots = 2
	other := replicaModel(10*placementGiB, 0)
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m, "other": other}, nil, 10)
	s.OnRequest(reqCh("other"))
	completeReplicaLoad(t, s, f, "other")
	for i := 0; i < 5; i++ {
		s.OnRequest(reqCh("m"))
	}
	completeReplicaLoad(t, s, f, "m")
	if len(f.starts) != 2 || len(f.stops) != 0 || s.inFlight["m"] != 2 || len(s.queued) != 3 {
		t.Fatalf("starts=%v active=%d queued=%d", f.starts, s.inFlight["m"], len(s.queued))
	}
}

func TestFIFO_TwoSlotsNoPressure(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	m := replicaModel(10*placementGiB, 2)
	m.Slots = 2
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	a, b := reqCh("m"), reqCh("m")
	s.OnRequest(a)
	s.OnRequest(b)
	completeReplicaLoad(t, s, f, "m")
	if len(f.starts) != 1 || s.inFlight["m"] != 2 || len(s.queued) != 0 {
		t.Fatalf("starts=%d active=%d queued=%d", len(f.starts), s.inFlight["m"], len(s.queued))
	}
}

func TestFIFO_LegacyLlamaWithoutParallel(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	m := replicaModel(10*placementGiB, 0)
	m.LlamaServer = true
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	first, second := reqCh("m"), reqCh("m")
	s.OnRequest(first)
	s.OnRequest(second)
	completeReplicaLoad(t, s, f, "m")
	if s.inFlight["m"] != 1 || len(s.queued) != 1 || len(f.starts) != 1 {
		t.Fatalf("active=%d queued=%d starts=%d", s.inFlight["m"], len(s.queued), len(f.starts))
	}
}
