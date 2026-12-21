package scheduler

import "testing"

func TestFIFO_QueuedRequestUsesPrimaryWhileReplicaStarts(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": replicaModel(10*placementGiB, 2)}, nil, 1)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	first, second, third := reqCh("m"), reqCh("m"), reqCh("m")
	s.OnRequest(first)
	completeReplicaLoad(t, s, f, "m")
	s.OnRequest(second)
	if s.active[ReplicaKey("m")] == nil {
		t.Fatal("replica did not start")
	}
	s.OnRequest(third)
	if len(s.queued) != 1 || s.queued[0].Respond != third.Respond {
		t.Fatalf("third request not queued: %+v", s.queued)
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "m"})
	if len(s.queued) != 0 || s.inFlight["m"] != 1 || lastGrant(t, f).req.Respond != third.Respond {
		t.Fatalf("primary did not serve queued request: queue=%v grants=%+v", s.queued, f.grants)
	}
	if s.active[ReplicaKey("m")] == nil || f.served(ReplicaKey("m")) != 0 {
		t.Fatal("replica was served or stopped before ready")
	}
	completeReplicaLoad(t, s, f, ReplicaKey("m"))
	if f.served(ReplicaKey("m")) != 1 || lastGrant(t, f).req.Respond != second.Respond {
		t.Fatalf("replica did not serve original request: %+v", f.grants)
	}
}

func TestFIFO_CompetingModelsReserveGPUOnce(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 1))
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"a": placementModel(20 * placementGiB), "b": placementModel(20 * placementGiB)}, nil, 1)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	first, second := reqCh("a"), reqCh("b")
	s.OnRequest(first)
	s.OnRequest(second)
	if len(f.starts) != 1 || f.starts[0].model != "a" || len(s.queued) != 1 || s.queued[0].Respond != second.Respond {
		t.Fatalf("competing loads: starts=%+v queue=%v", f.starts, s.queued)
	}
	if len(s.placement.residents) != 1 || s.placement.residents["a"] == nil {
		t.Fatalf("reservations=%v", s.placement.residents)
	}
	completeReplicaLoad(t, s, f, "a")
	if len(f.starts) != 1 || f.served("a") != 1 || f.served("b") != 0 {
		t.Fatalf("both models started: %+v", f.starts)
	}
}
