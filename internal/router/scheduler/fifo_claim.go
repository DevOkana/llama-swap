package scheduler

import (
	"strings"
	"time"
)

// placementClaimOwns reports whether req is the current claim owner.
func (s *FIFO) placementClaimOwns(req HandlerReq) bool {
	claim := s.placement.claim
	return claim != nil && req.Respond != nil && claim.respond == req.Respond
}

// releasePlacementClaim drops the claim when req owns it. It is idempotent and
// reports whether a claim was released, so every resolving path releases the
// owner exactly once.
func (s *FIFO) releasePlacementClaim(req HandlerReq) bool {
	if !s.placementClaimOwns(req) {
		return false
	}
	s.placement.claim = nil
	return true
}

// syncPlacementClaim drops a claim whose owner is no longer queued. A cancel,
// deadline, unload or shutdown removes the request first, and this is the one
// place that notices it afterwards.
func (s *FIFO) syncPlacementClaim() {
	claim := s.placement.claim
	if claim == nil {
		return
	}
	for _, queued := range s.queued {
		if queued.Respond == claim.respond {
			return
		}
	}
	s.placement.claim = nil
}

// placementClaimNeed derives the conservative GPU set and full-vector bytes an
// owner is waiting for. A single-GPU request may land on any alternative that
// is still viable once unprotected residents leave, so every viable deficit
// GPU is claimed with the full single demand. A split request is indivisible,
// so every positive entry of its exact vector is claimed. Reservations and
// committed loads are ignored on purpose: they are transient, and waiting
// through them is what reserves the future.
func placementClaimNeed(req Request, decision Decision, snapshot Snapshot) map[string]int64 {
	need := make(map[string]int64)
	if req.Single > 0 {
		protected := make([]int64, len(snapshot.GPUs))
		for _, inst := range snapshot.Instances {
			if inst.Protected {
				addVector(protected, inst.Vector)
			}
		}
		viable := make(map[string]bool, len(snapshot.GPUs))
		for i, gpu := range snapshot.GPUs {
			usable := subClamp(subClamp(subClamp(gpu.Capacity, gpu.Margin), gpu.External), protected[i])
			if usable >= req.singleForGPU(i) {
				viable[gpu.UUID] = true
			}
		}
		deficits := decision.Deficit
		if decision.Reason == ReasonRetainedByDemand && len(deficits) == 0 {
			_, avail := placementResources(snapshot)
			deficits = requestDeficit(snapshot, avail, req)
		}
		for _, deficit := range deficits {
			for i, gpu := range snapshot.GPUs {
				if deficit.Bytes > 0 && gpu.UUID == deficit.GPU && viable[gpu.UUID] {
					need[gpu.UUID] = req.singleForGPU(i)
					break
				}
			}
		}
	}
	if req.Split != nil {
		for i, bytes := range req.Split {
			if bytes <= 0 {
				continue
			}
			uuid := snapshot.GPUs[i].UUID
			if need[uuid] < bytes {
				need[uuid] = bytes
			}
		}
	}
	return need
}

// claimableWait reports whether decision is a capacity wait that future
// capacity could resolve. Compatible-instance waits are excluded: they already
// have a process and must not hold GPUs hostage.
func claimableWait(decision Decision) bool {
	if decision.Action != ActionWait {
		return false
	}
	switch decision.Reason {
	case ReasonTemporaryCapacity, ReasonExternalPressure, ReasonReservationPressure, ReasonRetainedByDemand:
		return true
	default:
		return false
	}
}

// placementClaimNeedFor replans one queued request and returns the claim it
// would hold, or nil when it is not a capacity wait.
func (s *FIFO) placementClaimNeedFor(req HandlerReq, now time.Time) map[string]int64 {
	canonical := s.placement.canonical(req.Model)
	if canonical == "" {
		return nil
	}
	model, ok := s.placement.cfg.Models[canonical]
	if !ok {
		return nil
	}
	decision, inventoryOK := s.placementPlanForRequest(req, canonical, now)
	if req.RequestID != "" {
		destination := strings.Join(decision.GPUs, ",")
		if decision.Action == ActionReuse {
			destination = decision.Instance
		}
		s.updateManualWait(req, destination, decision)
	}
	if !inventoryOK || !claimableWait(decision) {
		return nil
	}
	snapshot, snapshotOK := s.placementSnapshot()
	if !snapshotOK {
		return nil
	}
	return placementClaimNeed(model.Request, decision, snapshot)
}

// ensurePlacementClaim keeps exactly one owner: the head of the FIFO queue
// while its fresh plan is a future-feasible capacity wait. An existing owner
// is never replaced; its need is refreshed from the current snapshot so
// capacity that appears elsewhere is reflected.
func (s *FIFO) ensurePlacementClaim(now time.Time) {
	p := s.placement
	if len(s.queued) == 0 {
		p.claim = nil
		return
	}
	head := s.queued[0]
	if p.claim != nil {
		if p.claim.respond == head.Respond {
			p.claim.need = s.placementClaimNeedFor(head, now)
		}
		return
	}
	if head.Respond == nil {
		return
	}
	need := s.placementClaimNeedFor(head, now)
	if len(need) == 0 {
		return
	}
	p.claim = &placementClaim{
		respond:   head.Respond,
		canonical: p.canonical(head.Model),
		need:      need,
	}
}

// refreshPlacementClaim updates the owner's need from a freshly computed
// decision. A non-claimable decision leaves an empty need: it blocks nothing,
// but the single owner is kept until its request resolves.
func (s *FIFO) refreshPlacementClaim(req HandlerReq, decision Decision) {
	claim := s.placement.claim
	if claim == nil || req.Respond == nil || claim.respond != req.Respond {
		return
	}
	if !claimableWait(decision) {
		claim.need = nil
		return
	}
	snapshot, ok := s.placementSnapshot()
	if !ok {
		return
	}
	claim.need = placementClaimNeed(s.placement.cfg.Models[claim.canonical].Request, decision, snapshot)
}

// placementClaimBlocks reports whether decision would consume a GPU reserved
// for the claim owner. Only complete loads are blocked: reuse of an existing
// ready resident and loads on disjoint GPUs stay admissible, and the owner is
// never blocked by its own claim.
func (s *FIFO) placementClaimBlocks(req HandlerReq, decision Decision) bool {
	claim := s.placement.claim
	if claim == nil || decision.Action != ActionLoad {
		return false
	}
	if req.Respond != nil && req.Respond == claim.respond {
		return false
	}
	for _, uuid := range decision.GPUs {
		if claim.need[uuid] > 0 {
			return true
		}
	}
	return false
}
