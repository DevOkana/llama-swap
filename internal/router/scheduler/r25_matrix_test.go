package scheduler

import "testing"

func TestPlacement_ThreeNonconsecutiveGPUsSkipIneligible(t *testing.T) {
	gpus := []GPU{
		{UUID: "gpu-a", Rank: 0, Capacity: 24 * replicaGiB, Margin: replicaGiB},
		{UUID: "gpu-g", Rank: 1, Capacity: 24 * replicaGiB, Margin: replicaGiB, Offline: true},
		{UUID: "gpu-z", Rank: 2, Capacity: 24 * replicaGiB, Margin: replicaGiB},
	}
	instance := replicaInstance("m", "logical-a", replicaVector(gpus, map[string]int64{"gpu-a": 10 * replicaGiB}), InstanceSaturated, 2, false, false, replicaAgo(5))
	f := newFakePlacementEffects(gpus)
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"logical-a": replicaModel(10*replicaGiB, 2)}, nil, 2)
	got := s.planReplicasWithUnavailableGPUs("logical-a", replicaNow, Snapshot{GPUs: gpus, Instances: []Instance{instance}}, replicaRequest(), 2, PhysicalPlanner{})
	if got.Action != ActionLoad || len(got.GPUs) != 1 || got.GPUs[0] != "gpu-z" || len(got.Victims) != 0 {
		t.Fatalf("unexpected placement: %+v", got)
	}
	if len(got.Vector) != 3 || got.Vector[0] != 0 || got.Vector[1] != 0 || got.Vector[2] != 10*replicaGiB {
		t.Fatalf("unexpected vector: %v", got.Vector)
	}
}

func TestPlacement_SplitRequiresEachGPUToFit(t *testing.T) {
	gpus := []GPU{{UUID: "gpu-a", Rank: 0, Capacity: 10 * placementGiB}, {UUID: "gpu-z", Rank: 1, Capacity: 10 * placementGiB}}
	request := Request{LogicalID: "m", Signature: placementSignature(), Split: []int64{6 * placementGiB, 14 * placementGiB}}
	got := (PhysicalPlanner{}).Plan(placementNow, Snapshot{GPUs: gpus}, request)
	if got.Action == ActionLoad {
		t.Fatalf("accepted impossible per-GPU vector: %+v", got)
	}
}

func TestFIFO_SplitCapacityCountsInstanceOnce(t *testing.T) {
	now := placementNow
	f := newFakePlacementEffects(placementFreshGPUs(now))
	m := placementSplitModel([]int64{5 * placementGiB, 5 * placementGiB})
	m.Slots = 2
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	for i := 0; i < 3; i++ {
		s.OnRequest(reqCh("m"))
	}
	completeReplicaLoad(t, s, f, "m")
	if len(f.starts) != 1 || s.inFlight["m"] != 2 || len(s.queued) != 1 {
		t.Fatalf("starts=%d active=%d queued=%d", len(f.starts), s.inFlight["m"], len(s.queued))
	}
}
