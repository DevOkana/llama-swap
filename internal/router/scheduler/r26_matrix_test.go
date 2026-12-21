package scheduler

import "testing"

func TestFIFO_QueuedRequestUsesPrimaryWhileReplicaStarts(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": replicaModel(10*placementGiB, 2)}, nil, 1)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	first, second, third := reqCh("m"), reqCh("m"), reqCh("m")
	first.Sequence, second.Sequence, third.Sequence = 1, 2, 3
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
	// The primary frees first: the oldest waiting request takes it, even
	// though it was waiting for the starting replica.
	s.OnServeDone(ServeDoneEvent{ModelID: "m"})
	if s.inFlight["m"] != 1 || lastGrant(t, f).req.Respond != second.Respond {
		t.Fatalf("primary did not take the oldest waiting request: queue=%v grants=%+v", s.queued, f.grants)
	}
	if s.active[ReplicaKey("m")] == nil || f.served(ReplicaKey("m")) != 0 {
		t.Fatal("replica was served or stopped before ready")
	}
	completeReplicaLoad(t, s, f, ReplicaKey("m"))
	if f.served(ReplicaKey("m")) != 1 || lastGrant(t, f).req.Respond != third.Respond {
		t.Fatalf("replica did not serve the next request: %+v", f.grants)
	}
	if len(s.queued) != 0 {
		t.Fatalf("requests left queued: %v", s.queued)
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

func TestFIFO_DisableReplicaPolicyPreservesActiveRequests(t *testing.T) {
	s, f, _ := elasticFixture(t, 2, 1, 1)
	elasticLoadPair(t, s, f)
	model := s.placement.cfg.Models["m"]
	model.MaxReplicas = 0
	s.placement.cfg.Models["m"] = model
	s.OnRequest(reqCh("m"))
	if len(f.starts) != 2 || len(f.stops) != 0 || s.inFlight["m"] != 1 || s.inFlight[ReplicaKey("m")] != 1 {
		t.Fatalf("active copies disturbed: starts=%v stops=%v active=%v", f.starts, f.stops, s.inFlight)
	}
	s.OnServeDone(ServeDoneEvent{ModelID: ReplicaKey("m")})
	s.OnServeDone(ServeDoneEvent{ModelID: "m"})
	if len(f.starts) != 2 || len(f.stops) != 0 {
		t.Fatalf("disabled policy started or stopped a copy: starts=%v stops=%v", f.starts, f.stops)
	}
}

func TestFIFO_FreedSlotOnOfflineGPUDoesNotTakeReplicaWaiter(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": replicaModel(10*placementGiB, 2)}, nil, 1)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	first, second := reqCh("m"), reqCh("m")
	first.Sequence, second.Sequence = 1, 2
	s.OnRequest(first)
	completeReplicaLoad(t, s, f, "m")
	s.OnRequest(second)
	if s.active[ReplicaKey("m")] == nil {
		t.Fatal("replica did not start")
	}
	grants := len(f.grants)
	// The primary's GPU is confirmed offline, but the scheduler has not yet
	// handled the inventory event when the primary frees its slot.
	for i, bytes := range s.placement.residents["m"].vector {
		if bytes > 0 {
			f.gpus[i].Offline = true
		}
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "m"})
	if len(f.grants) != grants {
		t.Fatalf("waiter granted to an instance on an offline GPU: %+v", f.grants[grants:])
	}
	if sw := s.active[ReplicaKey("m")]; sw == nil || len(sw.waiters) != 1 || sw.waiters[0].Respond != second.Respond {
		t.Fatal("waiter left the starting replica")
	}
}

func TestFIFO_FreedSlotOnStoppingVictimDoesNotTakeReplicaWaiter(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": replicaModel(10*placementGiB, 2)}, nil, 1)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	first, second := reqCh("m"), reqCh("m")
	first.Sequence, second.Sequence = 1, 2
	s.OnRequest(first)
	completeReplicaLoad(t, s, f, "m")
	s.OnRequest(second)
	if s.active[ReplicaKey("m")] == nil {
		t.Fatal("replica did not start")
	}
	grants := len(f.grants)
	// The primary has been chosen as an eviction victim and is being stopped.
	s.placement.stoppingVictims["m"] = true
	s.OnServeDone(ServeDoneEvent{ModelID: "m"})
	if len(f.grants) != grants {
		t.Fatalf("waiter granted to an instance being stopped: %+v", f.grants[grants:])
	}
	if sw := s.active[ReplicaKey("m")]; sw == nil || len(sw.waiters) != 1 || sw.waiters[0].Respond != second.Respond {
		t.Fatal("waiter left the starting replica")
	}
}
