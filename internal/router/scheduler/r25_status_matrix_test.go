package scheduler

import "testing"

func TestFIFO_PlacementStatusShowsSlotsActiveAndWaiting(t *testing.T) {
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	m := replicaModel(10*placementGiB, 0)
	m.Slots = 2
	m.LlamaServer = true
	s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{"m": m}, nil, 10)
	s.placement.cfg.MaxQueuedRequestsPerModel = 3
	for _, id := range []string{"first", "second", "waiting"} {
		r := reqCh("m")
		r.RequestID = id
		s.OnRequest(r)
	}
	completeReplicaLoad(t, s, f, "m")
	status, err := s.PlacementStatus()
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Instances) != 1 {
		t.Fatalf("instances=%+v", status.Instances)
	}
	inst := status.Instances[0]
	if inst.Slots != 2 || inst.AdministrativeLimit != 10 || inst.Active != 2 || inst.State != InstanceSaturated || inst.SlotsSource != "config" {
		t.Fatalf("instance=%+v", inst)
	}
	found := false
	for _, r := range status.Requests {
		if r.ID == "waiting" && r.State == "pending" && r.Reason != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pending reason absent: %+v", status.Requests)
	}
}
