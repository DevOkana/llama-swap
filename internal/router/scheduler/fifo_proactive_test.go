package scheduler

import (
	"errors"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/process"
)

type proactiveRig struct {
	*testing.T
	s   *FIFO
	f   *fakePlacementEffects
	now *time.Time
	// served holds the requests in progress, oldest first.
	served []HandlerReq
}

// newProactiveRig has "m" ready on one of two GPUs with two verified slots. It
// opens its copy after three requests in 60 s; "b" fits only on an empty GPU.
func newProactiveRig(t *testing.T, edit func(map[string]PlacementModel)) *proactiveRig {
	t.Helper()
	return newProactiveRigGPUs(t, 2, edit)
}

func newProactiveRigGPUs(t *testing.T, gpus int, edit func(map[string]PlacementModel)) *proactiveRig {
	t.Helper()
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, gpus))
	for i := range f.gpus {
		f.gpus[i].Utilization = f.gpus[0].Utilization
	}
	f.stopConfirms = true
	m := replicaModel(15*placementGiB, 2)
	m.ProactiveRequests, m.ProactiveWindow = 3, time.Minute
	m.ReplicaQueueThreshold = 50
	m.ReplicaTTL = 5 * time.Minute
	models := map[string]PlacementModel{"m": m, "b": placementModel(15 * placementGiB)}
	if edit != nil {
		edit(models)
	}
	for id := range models {
		f.setState(id, process.StateStopped)
	}
	f.setState(ReplicaKey("m"), process.StateStopped)
	s, now := newReplicaFIFO(t, f, models, map[string]string{"alias": "m"}, 10)
	r := &proactiveRig{T: t, s: s, f: f, now: now}
	r.ask("m")
	f.setState("m", process.StateReady)
	ev := f.done("m", nil)
	ev.Slots = 2
	s.OnSwapDone(ev)
	return r
}

func (r *proactiveRig) ask(model string) HandlerReq {
	q := req(model)
	q.Inference = true
	q.RequestID = time.Duration(len(r.served)).String() + model
	r.served = append(r.served, q)
	r.s.OnRequest(q)
	return q
}

func (r *proactiveRig) finish(physical string) {
	r.s.OnServeDone(ServeDoneEvent{ModelID: physical, Inference: true})
}

func (r *proactiveRig) advance(d time.Duration) {
	*r.now = r.now.Add(d)
	for i := range r.f.gpus {
		r.f.gpus[i].Utilization.SampledAt = *r.now
	}
}

func (r *proactiveRig) copies() int {
	n := 0
	for _, start := range r.f.starts {
		if start.model == ReplicaKey("m") {
			n++
		}
	}
	return n
}

func (r *proactiveRig) wantCopies(n int, why string) {
	r.Helper()
	if got := r.copies(); got != n {
		r.Fatalf("%s: copies started=%d want %d", why, got, n)
	}
}

// heat fills the primary with the third request of the window.
func (r *proactiveRig) heat() {
	r.ask("alias")
	r.finish("m")
	r.ask("m")
}

func TestFIFO_ProactiveOpensCopyBeforeAnyoneWaits(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.ask("alias")
	r.wantCopies(0, "full primary with two requests")
	r.finish("m")
	r.ask("m")
	r.wantCopies(1, "third request fills the primary")
	if r.f.served("m") != 3 || len(r.s.queued) != 0 || r.s.inFlight[ReplicaKey("m")] != 0 {
		t.Fatalf("served=%d queued=%d replica in flight=%d", r.f.served("m"), len(r.s.queued), r.s.inFlight[ReplicaKey("m")])
	}
	primary, replica := r.f.starts[0].plan, r.f.starts[1].plan
	if primary.GPUs[0] == replica.GPUs[0] || len(replica.Victims) != 0 {
		t.Fatalf("primary on %v, copy on %v with victims %v", primary.GPUs, replica.GPUs, replica.Victims)
	}
	r.advance(8 * time.Second)
	completeReplicaLoad(t, r.s, r.f, ReplicaKey("m"))
	if got := r.s.placement.residents[ReplicaKey("m")].replicaReason; got != ReasonReplicaProactive {
		t.Fatalf("reason=%q", got)
	}
	if got := r.s.placement.timings["m"].load; got != 8*time.Second {
		t.Fatalf("measured load=%v", got)
	}
	r.ask("m")
	if r.f.served(ReplicaKey("m")) != 1 {
		t.Fatal("the next request did not use the copy")
	}
	for range 6 {
		r.ask("m")
	}
	r.wantCopies(1, "both copies exist")
}

func TestFIFO_ProactiveSkipsBusySpareGPU(t *testing.T) {
	for busy := range 3 {
		r := newProactiveRigGPUs(t, 3, nil)
		r.f.gpus[busy].Utilization.Percent = 30
		r.heat()
		r.wantCopies(1, "one spare GPU is unused")
		primary, replica := r.f.starts[0].plan.GPUs[0], r.f.starts[1].plan.GPUs[0]
		if replica == primary || replica == r.f.gpus[busy].UUID {
			t.Fatalf("primary on %s, busy %s, copy on %s", primary, r.f.gpus[busy].UUID, replica)
		}
	}
}

func TestFIFO_ProactiveStaysClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		edit   func(map[string]PlacementModel)
		before func(*proactiveRig)
	}{
		"disabled": {edit: func(m map[string]PlacementModel) { v := m["m"]; v.ProactiveRequests = 0; m["m"] = v }},
		"forced GPU": {edit: func(m map[string]PlacementModel) {
			v := m["m"]
			v.Policy = PlacementPolicy{Mode: "force", GPUs: []string{"gpu-0"}}
			m["m"] = v
		}},
		"unverified slots": {before: func(r *proactiveRig) { r.s.placement.residents["m"].verifiedSlots = 0 }},
		"pending slots":    {before: func(r *proactiveRig) { r.s.placement.residents["m"].capacityPending = true }},
		"old requests":     {before: func(r *proactiveRig) { r.advance(2 * time.Minute) }},
		"other context":    {before: func(r *proactiveRig) { r.s.placement.residents["m"].signature.Context = 1 }},
		"draining primary": {before: func(r *proactiveRig) { r.s.placement.residents["m"].draining = true }},
		"manual move":      {before: func(r *proactiveRig) { r.s.placement.moves["b"] = PlacementPolicy{} }},
		"GPU memory taken": {before: func(r *proactiveRig) {
			for i := range r.f.gpus {
				r.f.gpus[i].External = 10 * placementGiB
			}
		}},
		"GPU busy elsewhere": {before: func(r *proactiveRig) {
			for i := range r.f.gpus {
				r.f.gpus[i].Utilization.Percent = 30
			}
		}},
		"unknown GPU load": {before: func(r *proactiveRig) {
			for i := range r.f.gpus {
				r.f.gpus[i].Utilization.Valid = false
			}
		}},
		"GPU offline": {before: func(r *proactiveRig) {
			for i := range r.f.gpus {
				r.f.gpus[i].Suspect = true
			}
		}},
		"host memory": {before: func(r *proactiveRig) {
			r.s.placement.host.peaks = map[string]map[int]int64{"m": {r.s.placement.cfg.Models["m"].Request.Signature.Context: 8 * placementGiB}}
			r.s.OnHostMemory(time.Now(), placementGiB, 16*placementGiB, nil)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newProactiveRig(t, tc.edit)
			r.ask("alias")
			r.finish("m")
			if tc.before != nil {
				tc.before(r)
			}
			r.ask("m")
			r.wantCopies(0, name)
		})
	}
}

func TestFIFO_ProactiveCountsOnlyGrantedInferences(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.f.serveOK["m"] = false
	r.ask("m")
	r.ask("m")
	r.f.serveOK["m"] = true
	plain := req("m")
	r.s.OnRequest(plain)
	r.wantCopies(0, "disconnected callers and a non-inference request")
	if got := len(r.s.placement.proactive["m"].grants); got != 1 {
		t.Fatalf("counted=%d want 1", got)
	}
	for range 20 {
		r.s.recordProactiveGrant("m", "m")
	}
	if got := len(r.s.placement.proactive["m"].grants); got != 3 {
		t.Fatalf("history=%d want 3", got)
	}
}

func TestFIFO_ProactiveWaitsForOtherLoadsAndReevaluates(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.ask("b")
	r.heat()
	r.wantCopies(0, "another model is loading")
	completeReplicaLoad(t, r.s, r.f, "b")
	r.wantCopies(0, "the other GPU holds a model")
	r.finish("b")
	r.s.OnUnload([]string{"b"}, 0)
	r.wantCopies(1, "the other GPU is empty again")
}

func TestFIFO_ProactiveUnusedCopyCoolsDown(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.heat()
	r.advance(4 * time.Minute)
	completeReplicaLoad(t, r.s, r.f, ReplicaKey("m"))
	r.advance(4 * time.Minute)
	r.s.OnPlacementTimer()
	if r.s.placement.residents[ReplicaKey("m")] == nil {
		t.Fatal("idle time must count from ready")
	}
	r.advance(2 * time.Minute)
	r.s.OnPlacementTimer()
	if r.s.placement.residents[ReplicaKey("m")] != nil {
		t.Fatal("unused copy not unloaded by its idle timeout")
	}
	for range 3 {
		r.finish("m")
		r.ask("m")
	}
	r.wantCopies(1, "cooldown")
	status := r.s.proactiveStatus("m", *r.now)
	if status.Started != 1 || status.Unused != 1 || status.Recent != 3 || status.CooldownSeconds != 60 {
		t.Fatalf("status=%+v", *status)
	}
	r.advance(61 * time.Second)
	r.finish("m")
	r.ask("m")
	r.wantCopies(1, "one recent request after the cooldown")
	for range 2 {
		r.finish("m")
		r.ask("m")
	}
	r.wantCopies(2, "fresh demand after the cooldown")
}

func TestFIFO_ProactiveOpensWhenCooldownEnds(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.heat()
	r.s.OnSwapDone(r.f.done(ReplicaKey("m"), errors.New("boom")))
	if delay, ok := r.s.NextPlacementDelay(); ok {
		t.Fatalf("timer armed for %v without demand", delay)
	}
	r.advance(30 * time.Second)
	for range 3 {
		r.finish("m")
		r.ask("m")
	}
	r.wantCopies(1, "cooldown")
	delay, ok := r.s.NextPlacementDelay()
	if !ok || delay != 30*time.Second {
		t.Fatalf("delay=%v armed=%v", delay, ok)
	}
	r.advance(delay)
	r.s.OnPlacementTimer()
	r.wantCopies(2, "the cooldown ended with enough demand")
}

func TestFIFO_ProactiveFailureDoesNotLoopOrBlockQueue(t *testing.T) {
	r := newProactiveRig(t, func(m map[string]PlacementModel) { v := m["m"]; v.ReplicaQueueThreshold = 1; m["m"] = v })
	r.heat()
	r.s.OnSwapDone(r.f.done(ReplicaKey("m"), errors.New("boom")))
	r.wantCopies(1, "failed load")
	if r.f.errored("") != 0 {
		t.Fatal("a failed copy must not fail a request")
	}
	r.ask("m")
	r.wantCopies(2, "a waiting request still opens a copy during the cooldown")
	if got := r.f.starts[len(r.f.starts)-1].plan.ReplicaReason; got != ReasonReplicaQueueThreshold {
		t.Fatalf("reason=%q", got)
	}
}

func TestFIFO_ProactiveCopyYieldsToOtherModel(t *testing.T) {
	replica := ReplicaKey("m")
	t.Run("while loading", func(t *testing.T) {
		r := newProactiveRig(t, nil)
		r.heat()
		r.ask("b")
		late := r.ask("m")
		if len(r.s.active[replica].waiters) != 0 {
			t.Fatal("new work joined a copy that must yield")
		}
		completeReplicaLoad(t, r.s, r.f, replica)
		if r.f.served(replica) != 0 || r.f.states[replica] != process.StateStopped {
			t.Fatalf("copy served=%d state=%v", r.f.served(replica), r.f.states[replica])
		}
		if last := r.f.starts[len(r.f.starts)-1]; last.model != "b" {
			t.Fatalf("last load=%s want b", last.model)
		}
		r.finish("m")
		if got := lastGrant(t, r.f); got.req.RequestID != late.RequestID || got.model != "m" {
			t.Fatalf("late request granted on %s", got.model)
		}
	})
	t.Run("ready and idle", func(t *testing.T) {
		r := newProactiveRig(t, nil)
		r.heat()
		completeReplicaLoad(t, r.s, r.f, replica)
		r.ask("b")
		if last := r.f.starts[len(r.f.starts)-1]; last.model != "b" || r.f.states[replica] != process.StateStopped {
			t.Fatalf("last load=%s copy state=%v", last.model, r.f.states[replica])
		}
	})
	t.Run("while serving", func(t *testing.T) {
		r := newProactiveRig(t, nil)
		r.heat()
		completeReplicaLoad(t, r.s, r.f, replica)
		r.ask("m")
		r.ask("b")
		if r.f.states[replica] != process.StateReady {
			t.Fatal("stopped a copy that is serving")
		}
		r.finish(replica)
		if last := r.f.starts[len(r.f.starts)-1]; last.model != "b" {
			t.Fatalf("last load=%s want b", last.model)
		}
	})
	t.Run("the other caller leaves", func(t *testing.T) {
		r := newProactiveRig(t, nil)
		r.heat()
		b := r.ask("b")
		r.s.OnCancel(b)
		completeReplicaLoad(t, r.s, r.f, replica)
		if resident := r.s.placement.residents[replica]; resident == nil || resident.draining {
			t.Fatal("copy drained for nobody")
		}
	})
}

func TestFIFO_ProactiveUnloadAndStaleCompletion(t *testing.T) {
	r := newProactiveRig(t, nil)
	r.heat()
	stale := r.f.done(ReplicaKey("m"), nil)
	r.s.OnUnload([]string{"m"}, 0)
	r.s.OnSwapDone(stale)
	if len(r.s.placement.residents) != 0 || len(r.s.active) != 0 {
		t.Fatalf("residents=%d active=%d", len(r.s.placement.residents), len(r.s.active))
	}
	r.wantCopies(1, "after unload")
}

func TestFIFO_ProactiveLateSlotsReevaluate(t *testing.T) {
	r := newProactiveRig(t, nil)
	resident := r.s.placement.residents["m"]
	resident.verifiedSlots, resident.capacityPending = 0, true
	r.finish("m")
	r.ask("m")
	r.finish("m")
	r.ask("m")
	r.wantCopies(0, "slots still unknown")
	r.s.OnInstanceCapacity("m", resident.lifecycleGeneration, 1)
	r.wantCopies(1, "slots verified and full")
}
