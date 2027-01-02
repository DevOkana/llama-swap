package scheduler

import (
	"math"
	"sort"
	"strings"
	"time"
)

// ReplicaKey returns the deterministic private physical key of the second
// replica of logicalID. The first copy keeps logicalID itself as its key, and
// clients can never request this key: EnablePlacement rejects any canonical ID
// or alias that collides with it.
func ReplicaKey(logicalID string) string {
	return logicalID + replicaKeySuffix
}

// fanoutReplicaPlan returns the exact direct-single plan for a second copy of a
// just-ready primary when a cold burst is waiting on it. It refuses every case
// where a second process would be unsafe or unfair: replication is not opted
// in, fewer than two live waiters, split-only demand, no spare GPU, stale
// utilization, invalid pressure or inventory, older queued demand, both copies
// already present, or no primary capacity to serve the first waiter.
func (s *FIFO) fanoutReplicaPlan(primary, canonical string, waiters int, now time.Time) (Decision, bool) {
	if primary != canonical || waiters < 2 {
		return Decision{}, false
	}
	primarySlots := s.instanceCapacity(canonical, primary) - s.inFlight[primary]
	if primarySlots <= 0 || waiters <= primarySlots {
		return Decision{}, false
	}
	allowed, admissionReason := s.replicaAdmission(canonical, waiters-primarySlots)
	if !allowed {
		return Decision{}, false
	}
	decision, ok := s.spareReplicaPlan(canonical, now, false)
	decision.ReplicaReason = admissionReason
	return decision, ok
}

// spareReplicaPlan plans a second copy of a single-GPU primary on a GPU that
// nothing else uses or waits for. It never plans an eviction.
func (s *FIFO) spareReplicaPlan(canonical string, now time.Time, unused bool) (Decision, bool) {
	p := s.placement
	// A distributed instance is indivisible: never duplicate it with a
	// single-GPU replica even when the logical model also has a single demand.
	resident := p.residents[canonical]
	if resident == nil || positiveVectorEntries(resident.vector) != 1 {
		return Decision{}, false
	}
	model := p.cfg.Models[canonical]
	if model.Policy.Mode == "force" || model.Policy.Mode == "split" {
		return Decision{}, false
	}
	// An overridden context is not duplicated: the override changes the
	// process's real context (and possibly its memory), and changing an
	// existing resident's context is a separate drain/reload task.
	if resident.signature.Context != model.Request.Signature.Context {
		return Decision{}, false
	}
	if model.MaxReplicas < 2 || model.Request.Single <= 0 {
		return Decision{}, false
	}
	if s.residentCount(canonical) >= s.replicaCopies(canonical) {
		return Decision{}, false
	}
	replica := ReplicaKey(canonical)
	if _, loading := s.active[replica]; loading {
		return Decision{}, false
	}
	if s.inFlight[replica] > 0 {
		return Decision{}, false
	}
	if len(s.queued) > 0 {
		return Decision{}, false
	}
	s.reconcileResidents(now)
	if p.unaccounted {
		return Decision{}, false
	}
	snapshot, ok := s.placementSnapshot()
	if !ok {
		return Decision{}, false
	}
	model = p.cfg.Models[canonical]
	snapshot, _, _ = s.filteredPlacementSnapshot(canonical, snapshot)
	_, avail := placementResources(snapshot)
	for _, available := range avail {
		if available < 0 {
			return Decision{}, false
		}
	}
	maxAge := p.planner.UtilizationMaxAge
	if maxAge <= 0 {
		maxAge = defaultUtilizationMaxAge
	}
	gpu, ok := fanoutSpareGPU(snapshot, avail, model.Request, now, maxAge, unused)
	if !ok {
		return Decision{}, false
	}
	if p.claim != nil && p.claim.need[snapshot.GPUs[gpu].UUID] > 0 {
		return Decision{}, false
	}
	vector := make([]int64, len(snapshot.GPUs))
	vector[gpu] = model.Request.singleForGPU(gpu)
	if s.cfg.SerialLoads && len(s.active) > 0 && placementVectorBytes(vector) > 2048*(1<<20) {
		return Decision{}, false
	}
	return Decision{
		Action:  ActionLoad,
		Reason:  ReasonDirectSingle,
		GPUs:    []string{snapshot.GPUs[gpu].UUID},
		Vector:  vector,
		Context: resident.signature.Context,
	}, true
}

func (s *FIFO) fanoutReplicaPlanForWaiters(primary, canonical string, waiters []HandlerReq, now time.Time) (Decision, bool) {
	model := s.placement.cfg.Models[canonical]
	if model.Policy.Mode == "force" || model.Policy.Mode == "split" {
		return Decision{}, false
	}
	decision, ok := s.fanoutReplicaPlan(primary, canonical, len(waiters), now)
	if !ok {
		return Decision{}, false
	}
	primaryResident := s.placement.residents[primary]
	for _, waiter := range waiters {
		if !s.requestCanUsePlacement(waiter, canonical, primary, primaryResident.vector) ||
			!s.requestCanUsePlacement(waiter, canonical, ReplicaKey(canonical), decision.Vector) {
			return Decision{}, false
		}
	}
	return decision, s.hostPlan(HandlerReq{}, canonical, decision, Snapshot{}).Action == ActionLoad
}

// fanoutSpareGPU returns the lowest-ranked GPU that has no resident or
// reservation, is not active, directly fits one single-GPU instance, and has a
// fresh utilization sample. A stale sample makes its load comparison
// untrustworthy, so it is skipped rather than guessed. With unused set, a GPU
// that another program is working on is skipped too.
func fanoutSpareGPU(snapshot Snapshot, avail []int64, req Request, now time.Time, maxAge time.Duration, unused bool) (int, bool) {
	for _, gi := range gpuOrder(snapshot) {
		if gpuActive(snapshot, gi) {
			continue
		}
		if avail[gi] < req.singleForGPU(gi) {
			continue
		}
		if gpuHasResidentOrReservation(snapshot, gi) {
			continue
		}
		if !freshUtilization(snapshot.GPUs[gi].Utilization, now, maxAge) {
			continue
		}
		if unused && snapshot.GPUs[gi].Utilization.Percent > 0 {
			continue
		}
		return gi, true
	}
	return 0, false
}

// startPlacementFanout fills every currently free primary slot first, then
// atomically starts the second copy for the remaining waiters, up to that
// process's concurrency limit. Any excess keeps its logical reservation and
// waits in the queue. Every waiter keeps its own context and deadline.
func (s *FIFO) startPlacementFanout(primary, canonical string, live []HandlerReq, decision Decision, now time.Time) {
	replica := ReplicaKey(canonical)
	primarySlots := s.instanceCapacity(canonical, primary) - s.inFlight[primary]
	if primarySlots > len(live) {
		primarySlots = len(live)
	}
	for _, waiter := range live[:primarySlots] {
		s.grantPhysical(waiter, primary, canonical)
	}

	rest := live[primarySlots:]
	capacity := s.instanceCapacity(canonical, replica) - s.inFlight[replica]
	if capacity > len(rest) {
		capacity = len(rest)
	}
	s.startPlacementLoadWaiters(rest[:capacity], canonical, replica, decision, now)
	for _, waiter := range rest[capacity:] {
		s.enqueue(waiter)
	}
	s.logger.Debugf("%s: fanning out %s burst: primary serves %d, second copy takes %d, queued %d", s.name, canonical, primarySlots, capacity, len(rest)-capacity)
}

func (s *FIFO) directReplicaOnEmptyGPU(req HandlerReq, canonical string, request Request, policy PlacementPolicy, snapshot Snapshot) (Decision, bool) {
	model := s.placement.cfg.Models[canonical]
	if model.MaxReplicas != 2 || req.placementRetries > 0 || request.Single <= 0 || policy.Mode == "split" || policy.Mode == "instance" ||
		s.residentCount(canonical) != 1 {
		return Decision{}, false
	}
	_, available := placementResources(snapshot)
	order := gpuOrder(snapshot)
	if policy.Mode == "force" {
		if len(policy.GPUs) != 1 {
			return Decision{}, false
		}
		order = nil
		for i, gpu := range snapshot.GPUs {
			if gpu.UUID == policy.GPUs[0] {
				order = []int{i}
				break
			}
		}
		if len(order) == 0 {
			return Decision{}, false
		}
	} else if policy.Mode == "prefer" {
		if len(policy.GPUs) != 1 {
			return Decision{}, false
		}
		preferred := -1
		for i, gpu := range snapshot.GPUs {
			if gpu.UUID == policy.GPUs[0] {
				preferred = i
				break
			}
		}
		if preferred < 0 {
			return Decision{}, false
		}
		order = append([]int{preferred}, order...)
	}
	seen := make(map[int]bool, len(order))
	for _, gi := range order {
		if gi < 0 || gi >= len(snapshot.GPUs) || seen[gi] {
			continue
		}
		seen[gi] = true
		if gpuActive(snapshot, gi) || available[gi] < request.singleForGPU(gi) || gpuHasResidentOrReservation(snapshot, gi) {
			continue
		}
		vector := make([]int64, len(snapshot.GPUs))
		vector[gi] = request.singleForGPU(gi)
		decision := loadDecision(snapshot, vector, []int{gi}, nil, nil, ReasonDirectSingle)
		decision.Context = request.Signature.Context
		if s.validReplicaLoad(req, canonical, decision, snapshot) {
			return decision, true
		}
	}
	return Decision{}, false
}

func (s *FIFO) validReplicaLoad(req HandlerReq, canonical string, decision Decision, snapshot Snapshot) bool {
	model := s.placement.cfg.Models[canonical]
	if _, moving := s.placement.moves[canonical]; moving {
		return s.residentCount(canonical) == 0
	}
	if model.MaxReplicas != 2 || req.placementRetries > 0 || (req.PlacementMode != "" && req.PlacementMode != "force") || model.Request.Single <= 0 ||
		decision.Reason != ReasonDirectSingle || positiveVectorEntries(decision.Vector) != 1 || len(decision.GPUs) != 1 {
		return false
	}
	if s.residentCount(canonical) != 1 {
		return false
	}
	for _, resident := range s.placement.residents {
		if resident.logicalID == canonical && positiveVectorEntries(resident.vector) != 1 {
			return false
		}
	}
	_, available := placementResources(snapshot)
	for i, bytes := range decision.Vector {
		if bytes <= 0 {
			continue
		}
		if i >= len(snapshot.GPUs) || available[i] < bytes || gpuActive(snapshot, i) || gpuHasResidentOrReservation(snapshot, i) {
			return false
		}
	}
	return true
}

func (s *FIFO) maybeDrainReplicaFor(target string, contextTokens int, now time.Time) bool {
	p := s.placement
	if p == nil || target == "" {
		return false
	}
	snapshot, ok := s.placementSnapshot()
	if !ok {
		return false
	}
	request := p.cfg.Models[target].Request
	request.LogicalID = target
	if contextTokens > 0 {
		request.Signature.Context = contextTokens
	}
	// Capacity that is only occupied by running, unprotected instances may
	// become available after graceful drains. Test that future plan without
	// changing live accounting or treating protected residents as disposable.
	simulated := snapshot
	simulated.Instances = append([]Instance(nil), snapshot.Instances...)
	for i := range simulated.Instances {
		if !simulated.Instances[i].Protected {
			simulated.Instances[i].Active = 0
			simulated.Instances[i].Committed = false
			simulated.Instances[i].State = InstanceReady
		}
	}
	marked := false
	for _, inst := range snapshot.Instances {
		if !strings.HasSuffix(inst.Key, replicaKeySuffix) || inst.LogicalID == target || inst.Draining || inst.Protected {
			continue
		}
		if _, primary := p.residents[inst.LogicalID]; !primary {
			continue
		}
		decision := p.planner.Plan(now, simulated, request)
		victim := false
		for _, planned := range decision.Victims {
			if planned.Instance == inst.Key {
				victim = true
				break
			}
		}
		if decision.Action != ActionLoad || !victim {
			continue
		}
		if p.claim != nil && p.claim.canonical != target {
			for i, bytes := range inst.Vector {
				if bytes > 0 && p.claim.need[snapshot.GPUs[i].UUID] > 0 {
					victim = false
					break
				}
			}
			if !victim {
				continue
			}
		}
		resident := p.residents[inst.Key]
		if resident != nil {
			resident.draining = true
			resident.drainFor = target
			marked = true
		}
	}
	return marked
}

func (s *FIFO) reconcileReplicaDrains(now time.Time) bool {
	p := s.placement
	if p == nil {
		return false
	}
	changed := false
	queuedTarget := func(target string) bool {
		if _, moving := p.moves[target]; moving {
			return true
		}
		for _, req := range s.queued {
			if p.canonical(req.Model) == target && !reqCancelled(req) {
				return true
			}
		}
		return false
	}
	for key, resident := range p.residents {
		if !resident.draining {
			continue
		}
		if !queuedTarget(resident.drainFor) {
			resident.draining = false
			resident.drainFor = ""
			resident.drainRetry = time.Time{}
			continue
		}
		// A committed load owns this physical allocation even when it has not
		// granted any inference slots yet. Keep its resident and VRAM accounted
		// until SwapDone has delivered its assigned waiters.
		if s.inFlight[key] != 0 || s.active[key] != nil {
			continue
		}
		if resident.drainRetry.After(now) {
			continue
		}
		if p.claim != nil && p.claim.canonical != resident.drainFor {
			reserved := false
			for i, bytes := range resident.vector {
				if bytes > 0 && i < len(p.gpuOrder) && p.claim.need[p.gpuOrder[i]] > 0 {
					reserved = true
					break
				}
			}
			if reserved {
				continue
			}
		}
		resident.drainRetry = time.Time{}
		p.effects.StopProcesses(p.stopTimeout(), []string{key})
		state, known := p.effects.ModelState(key)
		if !known || !stoppedProcess(state) {
			resident.drainRetry = now.Add(time.Second)
			continue
		}
		delete(p.residents, key)
		delete(p.logicalByPhysical, key)
		for requestID, start := range p.serviceStarts {
			if start.physical == key {
				delete(p.serviceStarts, requestID)
			}
		}
		changed = true
	}
	return changed
}

func (s *FIFO) startPendingMoves(now time.Time) {
	p := s.placement
	for model, policy := range p.moves {
		stillResident := false
		loadingSource := false
		for _, resident := range p.residents {
			if resident.logicalID == model {
				stillResident = true
				if resident.committed || resident.state == InstanceLoading {
					loadingSource = true
				}
			}
		}
		if loadingSource {
			continue
		}
		impact, err := s.PreviewPlacementMove(model, policy.GPUs)
		if err != nil || impact["claimBlocked"] == true || impact["planAction"] != ActionLoad {
			continue
		}
		if stillResident {
			for _, resident := range p.residents {
				if resident.logicalID == model {
					resident.draining, resident.drainFor = true, model
				}
			}
			if s.reconcileReplicaDrains(now) {
				s.startPendingMoves(now)
			}
			continue
		}
		req := HandlerReq{Model: model, PlacementMode: policy.Mode, GPUUUIDs: append([]string(nil), policy.GPUs...)}
		decision, ok := s.placementPlanForRequest(req, model, now)
		if !ok || decision.Action != ActionLoad {
			// No unsafe speculative swap: retain the move as pending until a new
			// inventory or capacity event makes a direct target load possible.
			continue
		}
		if p.claim != nil && p.claim.canonical != model {
			blocked := false
			for _, uuid := range decision.GPUs {
				if p.claim.need[uuid] > 0 {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
		}
		if len(decision.Victims) > 0 {
			for _, victim := range decision.Victims {
				resident := p.residents[victim.Instance]
				if resident == nil || resident.protected || resident.committed || s.inFlight[victim.Instance] > 0 {
					continue
				}
				resident.draining, resident.drainFor = true, model
			}
			if s.reconcileReplicaDrains(now) {
				s.startPendingMoves(now)
			}
			continue
		}
		s.startPlacementLoadWaiters(nil, model, model, decision, now)
	}
}

// replicaAdmissionAllowed reports whether either admission policy permits a copy.
func (s *FIFO) replicaAdmissionAllowed(canonical string, queued int) bool {
	allowed, _ := s.replicaAdmission(canonical, queued)
	return allowed
}

func (s *FIFO) replicaAdmission(canonical string, queued int) (bool, Reason) {
	model := s.placement.cfg.Models[canonical]
	if model.MaxReplicas < 2 {
		return false, ReasonCompatibleSaturated
	}
	threshold := model.ReplicaQueueThreshold
	timing := s.placement.timings[canonical]
	measured := timing.loads > 0 && timing.services > 0 && timing.load > 0 && timing.service > 0
	if model.ReplicaQueueAuto {
		threshold = 0
		if !measured {
			threshold = s.detectedReplicaThreshold(canonical)
		}
	}
	if threshold > 0 && queued >= threshold {
		return true, ReasonReplicaQueueThreshold
	}
	if measured {
		active := 0
		for key, resident := range s.placement.residents {
			if resident.logicalID == canonical {
				active += s.inFlight[key]
			}
		}
		allowed, _ := s.replicaETASaving(canonical, active, queued)
		if allowed {
			return true, ReasonReplicaETASavings
		}
		return false, ReasonReplicaInsufficientSavings
	}
	if threshold > 0 {
		return false, ReasonReplicaBelowThreshold
	}
	return false, ReasonCompatibleSaturated
}

func (s *FIFO) detectedReplicaThreshold(canonical string) int {
	if resident := s.placement.residents[canonical]; resident != nil && !resident.capacityPending {
		return resident.verifiedSlots
	}
	return 0
}

// replicaETASaving is shared by admission and the status projection.
func (s *FIFO) replicaETASaving(canonical string, active, queued int) (bool, bool) {
	model := s.placement.cfg.Models[canonical]
	timing := s.placement.timings[canonical]
	estimator := s.placement.cfg.EstimateReplicaETA
	if estimator == nil {
		estimator = ReplicaETA
	}
	primaryETA, replicaETA, ok := estimator(active, queued, s.instanceCapacity(canonical, canonical), timing.load, timing.service)
	return ok && primaryETA-replicaETA > model.ReplicaMinSavings, ok
}

// automaticReplicaThreshold projects admission with a full primary. Search the
// bounded admission range rather than duplicating the ETA estimator formula.
func (s *FIFO) automaticReplicaThreshold(canonical string) ReplicaSettingStatus {
	timing := s.placement.timings[canonical]
	if timing.loads == 0 || timing.services == 0 || timing.load <= 0 || timing.service <= 0 {
		if slots := s.detectedReplicaThreshold(canonical); slots > 0 {
			value := float64(slots)
			return ReplicaSettingStatus{Value: &value, Source: "detected"}
		}
		return ReplicaSettingStatus{Source: "pending"}
	}
	status := ReplicaSettingStatus{Source: "measured"}
	slots := s.instanceCapacity(canonical, canonical)
	maxWaiting := s.logicalLimit(canonical) - slots
	if maxWaiting <= 0 {
		return status
	}
	// The estimator is monotonic up to its representable duration limit.
	// An invalid estimate is also an upper boundary; verify the result below.
	index := sort.Search(maxWaiting, func(i int) bool {
		allowed, valid := s.replicaETASaving(canonical, slots, i+1)
		return allowed || !valid
	})
	if index < maxWaiting {
		if allowed, _ := s.replicaETASaving(canonical, slots, index+1); allowed {
			value := float64(index + 1)
			status.Value = &value
		}
	}
	return status
}

// replicaCopies is the number of process copies permitted for a logical ID.
func (s *FIFO) replicaCopies(canonical string) int {
	if s.placement != nil && s.placement.cfg.Models[canonical].MaxReplicas >= 2 {
		return 2
	}
	return 1
}

// residentCount counts the scheduler's resident entries for a logical ID.
func (s *FIFO) residentCount(canonical string) int {
	count := 0
	for _, resident := range s.placement.residents {
		if resident.logicalID == canonical {
			count++
		}
	}
	return count
}

// replicaKeyForLoad picks the physical key of a new load: the primary while it
// is free, otherwise the private replica key. It returns "" when every
// permitted copy already has a resident.
func (s *FIFO) replicaKeyForLoad(canonical string) string {
	if s.residentCount(canonical) >= s.replicaCopies(canonical) {
		return ""
	}
	if _, occupied := s.placement.residents[canonical]; !occupied {
		return canonical
	}
	return ReplicaKey(canonical)
}

func (s *FIFO) observeReplicaLoad(logical string, sample time.Duration) {
	t := s.placement.timings[logical]
	t.load, t.loads = exponentialMovingAverage(t.load, t.loads, sample)
	s.placement.timings[logical] = t
}

func (s *FIFO) observeReplicaService(logical, physical string, sample time.Duration) {
	t := s.placement.timings[logical]
	t.service, t.services = exponentialMovingAverage(t.service, t.services, sample)
	s.placement.timings[logical] = t
	if resident := s.placement.residents[physical]; resident != nil {
		resident.serviceTime, resident.serviceCount = exponentialMovingAverage(resident.serviceTime, resident.serviceCount, sample)
	}
}

func exponentialMovingAverage(mean time.Duration, count int, sample time.Duration) (time.Duration, int) {
	if count <= 0 {
		return sample, 1
	}
	delta := (sample - mean) / 4
	if delta == 0 && sample != mean {
		if sample > mean {
			delta = 1
		} else {
			delta = -1
		}
	}
	mean += delta
	if count < math.MaxInt {
		count++
	}
	return mean, count
}
