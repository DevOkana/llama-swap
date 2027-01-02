package scheduler

import (
	"maps"
	"slices"
	"time"
)

// proactiveDemand is the recent demand of one model that may open its second
// copy before any request waits.
type proactiveDemand struct {
	// grants holds the times of the last ProactiveRequests granted inferences.
	grants []time.Time
	// copy is the generation of the copy started ahead of demand, zero if none.
	copy uint64
	used bool
	// notBefore keeps a copy that ended from being reopened at once.
	notBefore       time.Time
	started, unused int
}

// ReplicaProactiveStatus tells how close a model is to opening its second
// copy ahead of demand, and how earlier ones turned out.
type ReplicaProactiveStatus struct {
	Recent        int `json:"recentRequests"`
	Requests      int `json:"requests"`
	WindowSeconds int `json:"windowSeconds"`
	// CooldownSeconds is what is left of the wait after the last copy ended.
	CooldownSeconds int `json:"cooldownSeconds,omitempty"`
	Started         int `json:"started"`
	// Unused counts the copies that ended without serving a request.
	Unused int `json:"unused"`
}

func (s *FIFO) recordProactiveGrant(canonical, physical string) {
	p := s.placement
	n := p.cfg.Models[canonical].ProactiveRequests
	if n <= 0 {
		return
	}
	d := p.proactive[canonical]
	if d == nil {
		d = &proactiveDemand{}
		p.proactive[canonical] = d
	}
	if len(d.grants) >= n {
		d.grants = append(d.grants[:0], d.grants[len(d.grants)-n+1:]...)
	}
	d.grants = append(d.grants, p.cfg.Clock())
	if physical == ReplicaKey(canonical) {
		d.used = true
	}
}

// startProactiveReplicas opens at most one second copy for a model whose
// primary is full and whose recent demand reached its threshold. It runs after
// an event is settled, so real requests always get the free capacity first.
func (s *FIFO) startProactiveReplicas() {
	p := s.placement
	if len(p.proactive) == 0 {
		return
	}
	now := p.cfg.Clock()
	for _, canonical := range slices.Sorted(maps.Keys(p.proactive)) {
		d, model := p.proactive[canonical], p.cfg.Models[canonical]
		if d.copy != 0 {
			if r := p.residents[ReplicaKey(canonical)]; r != nil && r.lifecycleGeneration == d.copy {
				continue
			}
			if !d.used {
				d.unused++
			}
			d.copy, d.grants, d.notBefore = 0, nil, now.Add(model.ProactiveWindow)
		}
		if len(s.queued)+len(s.active)+len(p.moves)+len(p.contextTransitions) > 0 || p.claim != nil {
			continue
		}
		if len(d.grants) < model.ProactiveRequests || now.Sub(d.grants[0]) > model.ProactiveWindow || now.Before(d.notBefore) {
			continue
		}
		primary := p.residents[canonical]
		if primary == nil || primary.state != InstanceReady || primary.committed || primary.draining || primary.transitioning ||
			primary.capacityPending || primary.verifiedSlots <= 0 || s.inFlight[canonical] < s.instanceCapacity(canonical, canonical) {
			continue
		}
		decision, ok := s.spareReplicaPlan(canonical, now)
		if !ok || !s.gpuUnused(decision.GPUs[0]) ||
			s.hostPlan(HandlerReq{}, canonical, decision, Snapshot{}).Action != ActionLoad {
			continue
		}
		decision.ReplicaReason = ReasonReplicaProactive
		s.startPlacementLoadWaiters(nil, canonical, ReplicaKey(canonical), decision, now)
		d.copy, d.used = s.nextGeneration, false
		d.started++
		s.logger.Infof("%s: opening a second copy of %s on %s ahead of demand", s.name, canonical, decision.GPUs[0])
	}
}

// gpuUnused reports whether no process outside the scheduler is working on the
// GPU. A copy nobody asked for must not compete with it.
func (s *FIFO) gpuUnused(uuid string) bool {
	gpus, ok := s.placement.gpuSnapshot()
	if !ok {
		return false
	}
	i := slices.IndexFunc(gpus, func(gpu GPU) bool { return gpu.UUID == uuid })
	return i >= 0 && gpus[i].Utilization.Percent == 0
}

func (s *FIFO) proactiveStatus(canonical string, now time.Time) *ReplicaProactiveStatus {
	model := s.placement.cfg.Models[canonical]
	if model.ProactiveRequests <= 0 {
		return nil
	}
	out := &ReplicaProactiveStatus{Requests: model.ProactiveRequests, WindowSeconds: int(model.ProactiveWindow / time.Second)}
	if d := s.placement.proactive[canonical]; d != nil {
		for _, at := range d.grants {
			if now.Sub(at) <= model.ProactiveWindow {
				out.Recent++
			}
		}
		if left := d.notBefore.Sub(now); left > 0 {
			out.CooldownSeconds = int((left + time.Second - 1) / time.Second)
		}
		out.Started, out.Unused = d.started, d.unused
	}
	return out
}
