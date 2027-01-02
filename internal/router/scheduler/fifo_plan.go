package scheduler

import (
	"sort"
	"time"
)

func (s *FIFO) directLoad(decision Decision, canonical string) bool {
	return directSingleLoad(decision) || directSplitLoad(decision, s.placement.cfg.Models[canonical])
}

func placementVectorBytes(vector []int64) int64 {
	var total int64
	for _, bytes := range vector {
		if bytes > 0 {
			total = addClamp(total, bytes)
		}
	}
	return total
}

// positiveVectorEntries counts the GPUs a memory vector actually occupies.
func positiveVectorEntries(vector []int64) int {
	positive := 0
	for _, bytes := range vector {
		if bytes > 0 {
			positive++
		}
	}
	return positive
}

// uniqueStrings reports whether every value is present exactly once and none
// is empty, so a GPU list can be matched against a vector without aliasing.
func uniqueStrings(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

// directSingleLoad is a complete one-GPU load with no victims committed to one
// positive vector entry. The request may also have a split fallback; the
// decision, not the model, proves this load is single-GPU.
func directSingleLoad(decision Decision) bool {
	return decision.Action == ActionLoad &&
		decision.Reason == ReasonDirectSingle &&
		len(decision.GPUs) == 1 &&
		len(decision.Vector) > 0 &&
		len(decision.Victims) == 0 &&
		positiveVectorEntries(decision.Vector) == 1
}

// directSplitLoad is a complete split load: the whole configured vector, one
// distinct GPU per positive entry, no victims and no partial reservation.
func directSplitLoad(decision Decision, model PlacementModel) bool {
	return decision.Action == ActionLoad &&
		decision.Reason == ReasonDirectSplit &&
		model.Request.Split != nil &&
		len(decision.Victims) == 0 &&
		len(decision.GPUs) >= 2 &&
		uniqueStrings(decision.GPUs) &&
		equalVector(decision.Vector, model.Request.Split) &&
		positiveVectorEntries(decision.Vector) == len(decision.GPUs)
}

// placementSnapshot is an immutable view rebuilt from the injected GPU
// callback plus the scheduler's own resident accounting. The callback result
// is normalized to the frozen UUID order; ok is false when the inventory is
// invalid. Residents are keyed physically, so a logical ID can appear as one
// or two instances; each physical entry counts its vector exactly once.
func (s *FIFO) placementSnapshot() (Snapshot, bool) {
	p := s.placement
	gpus, ok := p.gpuSnapshot()
	if !ok {
		return Snapshot{}, false
	}
	snapshot := Snapshot{GPUs: gpus}
	actualByInstance := map[string]map[string]int64(nil)
	if p.cfg.InstanceMemory != nil {
		actualByInstance = p.cfg.InstanceMemory()
	}

	ids := make([]string, 0, len(p.residents))
	for id := range p.residents {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		resident := p.residents[id]
		state := resident.state
		if resident.committed {
			state = InstanceLoading
		}
		active := s.inFlight[resident.key]
		if state == InstanceReady && active >= s.instanceCapacity(resident.logicalID, resident.key) {
			state = InstanceSaturated
		}
		if resident.state == InstanceReady && !resident.committed {
			if model, ok := p.cfg.Models[resident.logicalID]; ok && model.Request.Split == nil {
				for gpuIndex, gpu := range gpus {
					if resident.vector[gpuIndex] <= 0 {
						continue
					}
					actual := actualByInstance[resident.key][gpu.UUID]
					if actual <= resident.vector[gpuIndex] {
						continue
					}
					resident.vector[gpuIndex] = actual
					key := learnedMemoryKey{signature: resident.signature, gpuUUID: gpu.UUID}
					if actual > p.learned[key] {
						p.learned[key] = actual
					}
				}
			}
		}
		snapshot.Instances = append(snapshot.Instances, Instance{
			Key:                 resident.key,
			LogicalID:           resident.logicalID,
			Signature:           resident.signature,
			State:               state,
			Vector:              append([]int64(nil), resident.vector...),
			Active:              active,
			ServiceTime:         resident.serviceTime,
			Demand:              p.modelDemand(resident.logicalID, p.cfg.Clock()),
			Protected:           resident.protected || resident.transitioning,
			ConfiguredProtected: resident.protected,
			Transitioning:       resident.transitioning,
			Committed:           resident.committed,
			Draining:            resident.draining,
			Opportunistic:       resident.key == ReplicaKey(resident.logicalID) && s.residentCount(resident.logicalID) > 1,
			LastActive:          resident.lastActive,
		})
	}
	for modelID, model := range p.cfg.Models {
		if model.Request.Split != nil {
			continue
		}
		model.Request.SingleByGPU = learnedDemandByGPU(p.learned, model.Request.Signature, gpus, model.Request.Single)
		p.cfg.Models[modelID] = model
	}
	return snapshot, true
}

func learnedDemandByGPU(learned map[learnedMemoryKey]int64, signature ProcessSignature, gpus []GPU, configured int64) []int64 {
	demands := make([]int64, len(gpus))
	for i, gpu := range gpus {
		demands[i] = configured
		if measured := learned[learnedMemoryKey{signature: signature, gpuUUID: gpu.UUID}]; measured > demands[i] {
			demands[i] = measured
		}
	}
	return demands
}

// placementPlan computes the plan for canonical using the model's configured
// context. ok is false when the GPU inventory changed since EnablePlacement;
// callers must defer, not act.
func (s *FIFO) placementPlan(canonical string, now time.Time) (Decision, bool) {
	return s.placementPlanForContext(canonical, 0, now)
}

// placementPlanForContext computes the plan for canonical at the request's
// context, or the model's configured context when contextTokens is zero. ok is
// false when the GPU inventory changed since EnablePlacement; callers must
// defer, not act.
func (s *FIFO) placementPlanForContext(canonical string, contextTokens int, now time.Time) (Decision, bool) {
	snapshot, ok := s.placementSnapshot()
	if !ok {
		return Decision{Action: ActionWait, Reason: ReasonInvalidInput, Detail: "GPU inventory changed since placement was enabled"}, false
	}
	model := s.placement.cfg.Models[canonical]
	request := model.Request
	request.LogicalID = canonical
	if contextTokens > 0 {
		request.Signature.Context = contextTokens
	}
	if request.Split == nil {
		request.SingleByGPU = learnedDemandByGPU(s.placement.learned, request.Signature, snapshot.GPUs, request.Single)
	}
	decision := s.planReplicasWithUnavailableGPUs(canonical, now, snapshot, request, model.MaxReplicas, s.plannerForPolicy(model.Policy))
	decision.Context = request.Signature.Context
	if decision.Action == ActionReject && s.maybeDrainReplicaFor(canonical, contextTokens, now) {
		return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Instance: canonical, Context: request.Signature.Context}, true
	}
	if decision.Action == ActionLoad && decision.Reason == ReasonDirectSingle && s.residentCount(canonical) > 0 &&
		!s.replicaAdmissionAllowed(canonical, s.placementQueueDemand(canonical, &HandlerReq{Model: canonical})) {
		return Decision{Action: ActionWait, Reason: ReasonCompatibleSaturated, Instance: canonical, Context: request.Signature.Context}, true
	}
	return s.hostPlan(HandlerReq{Model: canonical}, canonical, decision, snapshot), true
}

// placementPlanForRequest preserves the request's retry constraints while
// recomputing against a fresh snapshot. A failed single-GPU load gets one
// alternate-GPU attempt; it cannot silently turn into a split or replica plan.
func (s *FIFO) placementPlanForRequest(req HandlerReq, canonical string, now time.Time) (Decision, bool) {
	snapshot, ok := s.placementSnapshot()
	if !ok {
		return Decision{Action: ActionWait, Reason: ReasonInvalidInput, Detail: "GPU inventory changed since placement was enabled"}, false
	}
	return s.placementPlanForRequestSnapshot(req, canonical, now, snapshot)
}

func (s *FIFO) placementPlanForRequestSnapshot(req HandlerReq, canonical string, now time.Time, snapshot Snapshot) (Decision, bool) {
	d, ok := s.planPlacementRequestSnapshot(req, canonical, now, snapshot, true)
	return s.hostPlan(req, canonical, d, snapshot), ok
}

func (s *FIFO) plannerForPolicy(policy PlacementPolicy) PhysicalPlanner {
	planner := s.placement.planner
	if policy.Mode != "" && policy.Mode != "auto" {
		planner.EvictionPolicy = "lru"
	}
	return planner
}

func (s *FIFO) planReplicasWithUnavailableGPUs(modelID string, now time.Time, snapshot Snapshot, request Request, replicas int, planner PhysicalPlanner) Decision {
	filtered, offline, circuit := s.filteredPlacementSnapshot(modelID, snapshot)
	decision := planner.PlanReplicas(now, filtered, request, replicas)
	if decision.Action == ActionReject && decision.Reason == ReasonImpossible && hasSuspectGPU(snapshot) {
		return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Detail: "waiting for GPU health probe"}
	}
	return s.unavailableGPUReason(now, snapshot, decision, request, replicas, offline, circuit)
}

func hasSuspectGPU(snapshot Snapshot) bool {
	for _, gpu := range snapshot.GPUs {
		if gpu.Suspect {
			return true
		}
	}
	return false
}

func (s *FIFO) unavailableGPUReason(now time.Time, fullSnapshot Snapshot, decision Decision, request Request, replicas int, offline, circuit bool) Decision {
	if decision.Action != ActionReject || decision.Reason != ReasonImpossible || (!offline && !circuit) {
		return decision
	}
	originalSnapshot := cloneManualPlacementSnapshot(fullSnapshot)
	originalSnapshot.Instances = nil
	original := s.placement.planner.PlanReplicas(now, originalSnapshot, request, replicas)
	if original.Action == ActionReject {
		return decision
	}
	if offline {
		return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Detail: "waiting for an unavailable GPU to recover"}
	} else {
		decision.Reason = ReasonCircuitOpen
		decision.Detail = "GPU placement has failed three consecutive starts; retry is blocked for 60 seconds"
	}
	return decision
}

func (s *FIFO) filteredPlacementSnapshot(modelID string, snapshot Snapshot) (Snapshot, bool, bool) {
	filtered := cloneManualPlacementSnapshot(snapshot)
	offline, circuit := false, false
	for i := range filtered.GPUs {
		gpu := &filtered.GPUs[i]
		blocked := gpu.Offline || gpu.Suspect
		if s.placement.cfg.GPUStartBlocked != nil && s.placement.cfg.GPUStartBlocked(modelID, gpu.UUID) {
			blocked, circuit = true, true
		}
		if !blocked {
			continue
		}
		if gpu.Offline {
			offline = true
		}
		gpu.Margin, gpu.External = gpu.Capacity, 0
	}
	if offline {
		for i := range filtered.Instances {
			for gpuIndex, bytes := range filtered.Instances[i].Vector {
				if bytes > 0 && gpuIndex < len(filtered.GPUs) && filtered.GPUs[gpuIndex].Offline {
					filtered.Instances[i].LogicalID = "__placement-offline-gpu__"
					break
				}
			}
		}
	}
	return filtered, offline, circuit
}

// readyResidentOn reports whether a ready instance of the model already runs
// on the GPU; a suspect GPU blocks new loads but not such an instance.
func (s *FIFO) readyResidentOn(canonical string, signature ProcessSignature, snapshot Snapshot, uuid string) bool {
	for _, resident := range s.placement.residents {
		if resident.logicalID != canonical || resident.signature != signature || resident.state != InstanceReady || resident.draining {
			continue
		}
		for i, bytes := range resident.vector {
			if bytes > 0 && i < len(snapshot.GPUs) && snapshot.GPUs[i].UUID == uuid {
				return true
			}
		}
	}
	return false
}

func (s *FIFO) planPlacementRequestSnapshot(req HandlerReq, canonical string, now time.Time, snapshot Snapshot, applyGuards bool) (Decision, bool) {
	model := s.placement.cfg.Models[canonical]
	request := model.Request
	request.LogicalID = canonical
	if req.ContextTokens > 0 {
		request.Signature.Context = req.ContextTokens
	}
	if request.Split == nil {
		request.SingleByGPU = learnedDemandByGPU(s.placement.learned, request.Signature, snapshot.GPUs, request.Single)
	}
	maxReplicas := model.MaxReplicas
	if req.placementRetries > 0 {
		request.Split = nil
		maxReplicas = 1
	}
	policy := model.Policy
	if req.PlacementMode != "" {
		policy = PlacementPolicy{Mode: req.PlacementMode, GPUs: append([]string(nil), req.GPUUUIDs...)}
		if policy.Mode != "force" {
			maxReplicas = 1
		}
	}
	snapshot.WaitAge = s.placementWaitAge(req, now)
	planner := s.plannerForPolicy(policy)
	if policy.Mode == "force" || policy.Mode == "split" {
		for _, uuid := range policy.GPUs {
			for _, gpu := range snapshot.GPUs {
				if gpu.UUID != uuid {
					continue
				}
				if gpu.Offline {
					return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Detail: "forced GPU " + uuid + " is unavailable; waiting for recovery"}, false
				}
				if gpu.Suspect && !s.readyResidentOn(canonical, request.Signature, snapshot, uuid) {
					return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Detail: "forced GPU " + uuid + " is being probed"}, false
				}
				if s.placement.cfg.GPUStartBlocked != nil && s.placement.cfg.GPUStartBlocked(canonical, uuid) {
					return Decision{Action: ActionReject, Reason: ReasonCircuitOpen, Detail: "GPU " + uuid + " is blocked for 60 seconds after repeated start failures"}, true
				}
			}
		}
	}
	fullSnapshot := snapshot
	snapshot, _, _ = s.filteredPlacementSnapshot(canonical, snapshot)
	for i := range snapshot.Instances {
		instance := &snapshot.Instances[i]
		if instance.LogicalID == canonical && instance.Signature != request.Signature {
			instance.LogicalID = "__placement-incompatible-context__"
			instance.Signature = ProcessSignature{Weights: "placement-incompatible-context"}
			instance.Protected = true
		}
	}
	preferredGPU := ""
	switch policy.Mode {
	case "", "auto":
	case "prefer":
		if len(policy.GPUs) != 1 || !snapshotHasGPU(snapshot, policy.GPUs[0]) {
			return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "preferred GPU UUID is not configured"}, true
		}
		preferredGPU = policy.GPUs[0]
	case "force":
		if len(policy.GPUs) != 1 || !snapshotHasGPU(snapshot, policy.GPUs[0]) {
			return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "forced GPU UUID is not configured"}, true
		}
		restrictSnapshotForRequest(snapshot, policy.GPUs, canonical)
	case "split":
		if len(policy.GPUs) < 2 || !placementVectorWithin(snapshot, request.Split, policy.GPUs) {
			return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "split policy requires a compatible configured split vector and GPU set"}, true
		}
		request.Single = 0
		restrictSnapshotForRequest(snapshot, policy.GPUs, canonical)
	case "instance":
		if len(policy.GPUs) != 1 {
			return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "instance policy requires one physical instance ID"}, true
		}
		resident := s.placement.residents[policy.GPUs[0]]
		if resident == nil || resident.logicalID != canonical || resident.signature != request.Signature {
			return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "requested instance is not a compatible resident"}, true
		}
		if !instanceGPUsOnline(snapshot, Instance{Vector: resident.vector}) {
			return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Instance: resident.key, Detail: "instance GPU is unavailable"}, true
		}
		if resident.draining {
			return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Instance: resident.key, Detail: "instance is draining"}, true
		}
		if resident.committed || resident.state == InstanceLoading || s.inFlight[resident.key] >= s.instanceCapacity(canonical, resident.key) {
			return Decision{Action: ActionWait, Reason: ReasonCompatibleSaturated, Instance: resident.key}, true
		}
		return Decision{Action: ActionReuse, Reason: ReasonCompatibleReady, Instance: resident.key, Context: request.Signature.Context}, true
	default:
		return Decision{Action: ActionReject, Reason: ReasonInvalidInput, Detail: "unknown placement policy"}, true
	}
	if req.placementExcludedGPU != "" {
		used, _ := placementResources(snapshot)
		found := false
		for i := range snapshot.GPUs {
			gpu := &snapshot.GPUs[i]
			if gpu.UUID != req.placementExcludedGPU {
				continue
			}
			found = true
			// Model the failed device as fully occupied by its accounted
			// residents/reservations. Protect those instances in this planning
			// snapshot so an eviction plan cannot select the failed GPU again.
			// This is an immutable planning view; the live budget is untouched.
			gpu.Capacity = addClamp(gpu.Margin, used[i])
			if gpu.Capacity == 0 {
				gpu.Capacity = 1
				gpu.Margin = 1
			}
			gpu.External = 0
			for j := range snapshot.Instances {
				if snapshot.Instances[j].Vector[i] > 0 {
					snapshot.Instances[j].Protected = true
				}
			}
			break
		}
		if !found {
			return Decision{Action: ActionWait, Reason: ReasonInvalidInput, Detail: "failed GPU is no longer in the configured inventory"}, false
		}
	}
	decision := planner.PlanReplicas(now, snapshot, request, maxReplicas)
	if decision.Action == ActionReject && decision.Reason == ReasonImpossible && hasSuspectGPU(fullSnapshot) {
		return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Detail: "waiting for GPU health probe"}, false
	}
	_, offline, circuit := s.filteredPlacementSnapshot(canonical, fullSnapshot)
	decision = s.unavailableGPUReason(now, fullSnapshot, decision, request, maxReplicas, offline, circuit)
	decision = s.keepConversation(req, canonical, snapshot, request, decision, now)
	decision.Context = request.Signature.Context
	if preferredGPU != "" {
		if decision.Action == ActionReuse || (decision.Action == ActionWait && (decision.Reason == ReasonCompatibleCommitted || decision.Reason == ReasonCompatibleLoading || decision.Reason == ReasonCompatibleSaturated)) {
			// Keep an already compatible instance; a soft preference does not migrate it.
		} else {
			directRequest := request
			directRequest.Split = nil
			preferredSnapshot := cloneManualPlacementSnapshot(snapshot)
			restrictSnapshotToGPUs(preferredSnapshot, []string{preferredGPU})
			preferred := planner.Plan(now, preferredSnapshot, directRequest)
			preferred.Context = request.Signature.Context
			preferredDirect := preferred.Action == ActionLoad && preferred.Reason == ReasonDirectSingle &&
				len(preferred.GPUs) == 1 && preferred.GPUs[0] == preferredGPU
			if preferredDirect {
				decision = preferred
			} else {
				fallback := planner.Plan(now, snapshot, directRequest)
				fallback.Context = request.Signature.Context
				fallbackDirect := fallback.Action == ActionLoad && fallback.Reason == ReasonDirectSingle &&
					len(fallback.GPUs) == 1 && fallback.GPUs[0] != preferredGPU
				if fallbackDirect {
					fallback.Detail = "preferred GPU " + preferredGPU + " unavailable; fell back to GPU " + fallback.GPUs[0]
					decision = fallback
				} else if preferred.Action == ActionLoad && preferred.Reason == ReasonEvictSingle &&
					len(preferred.GPUs) == 1 && preferred.GPUs[0] == preferredGPU {
					// Prefer every allocation that fits without eviction, then evict
					// on the preferred GPU before considering a fallback eviction.
					decision = preferred
				} else if fallback.Action == ActionLoad && fallback.Reason == ReasonEvictSingle &&
					len(fallback.GPUs) == 1 && fallback.GPUs[0] != preferredGPU {
					decision = fallback
				}
			}
		}
	}
	if applyGuards && decision.Action == ActionLoad && s.residentCount(canonical) > 0 && !s.validReplicaLoad(req, canonical, decision, snapshot) {
		if replica, ok := s.directReplicaOnEmptyGPU(req, canonical, request, policy, snapshot); ok {
			decision = replica
		} else {
			decision = Decision{Action: ActionWait, Reason: ReasonCompatibleSaturated, Instance: canonical, Context: request.Signature.Context, Detail: "another instance may load only as an eligible replica on a distinct empty GPU"}
		}
	}
	if applyGuards && decision.Action == ActionReject && decision.Reason == ReasonImpossible {
		if temporaryCapacityWouldFreePlacement(s.placement.planner, now, snapshot, request) {
			decision = Decision{Action: ActionWait, Reason: ReasonCompatibleSaturated, Detail: "placement capacity is temporarily occupied"}
		}
	}
	if applyGuards && decision.Action == ActionReject && s.maybeDrainReplicaFor(canonical, request.Signature.Context, now) {
		return Decision{Action: ActionWait, Reason: ReasonTemporaryCapacity, Instance: canonical, Context: request.Signature.Context}, true
	}
	if applyGuards && model.MaxReplicas == 2 && s.residentCount(canonical) == 1 {
		if decision.Action == ActionLoad && decision.Reason == ReasonDirectSingle {
			allowed, reason := s.replicaAdmission(canonical, s.placementQueueDemand(canonical, &req))
			if !allowed {
				return Decision{Action: ActionWait, Reason: ReasonCompatibleSaturated, ReplicaReason: reason, Instance: canonical, Context: request.Signature.Context}, true
			}
			decision.ReplicaReason = reason
		} else if decision.Action == ActionWait && decision.Reason == ReasonCompatibleSaturated && policy.Mode != "instance" && policy.Mode != "split" {
			decision.ReplicaReason = ReasonReplicaNoEmptyGPU
		}
	}
	return decision, true
}

func cloneManualPlacementSnapshot(snapshot Snapshot) Snapshot {
	clone := snapshot
	clone.GPUs = append([]GPU(nil), snapshot.GPUs...)
	clone.Instances = append([]Instance(nil), snapshot.Instances...)
	for i := range clone.Instances {
		clone.Instances[i].Vector = append([]int64(nil), snapshot.Instances[i].Vector...)
	}
	clone.Reservations = append([]Reservation(nil), snapshot.Reservations...)
	for i := range clone.Reservations {
		clone.Reservations[i].Vector = append([]int64(nil), snapshot.Reservations[i].Vector...)
	}
	return clone
}

func temporaryCapacityWouldFreePlacement(planner PhysicalPlanner, now time.Time, snapshot Snapshot, request Request) bool {
	simulated := cloneManualPlacementSnapshot(snapshot)
	kept := simulated.Instances[:0]
	for _, instance := range simulated.Instances {
		configuredProtected := instance.ConfiguredProtected || (instance.Protected && !instance.Transitioning)
		if configuredProtected {
			kept = append(kept, instance)
		}
	}
	simulated.Instances = kept
	decision := planner.Plan(now, simulated, request)
	return decision.Action != ActionReject
}

func snapshotHasGPU(snapshot Snapshot, uuid string) bool {
	for _, gpu := range snapshot.GPUs {
		if gpu.UUID == uuid {
			return true
		}
	}
	return false
}

func restrictSnapshotToGPUs(snapshot Snapshot, allowed []string) {
	keep := make(map[string]bool, len(allowed))
	for _, uuid := range allowed {
		keep[uuid] = true
	}
	used, _ := placementResources(snapshot)
	for i := range snapshot.GPUs {
		if keep[snapshot.GPUs[i].UUID] {
			continue
		}
		gpu := &snapshot.GPUs[i]
		gpu.Capacity = addClamp(gpu.Margin, addClamp(gpu.External, used[i]))
		if gpu.Capacity == 0 {
			// Preserve a valid snapshot while leaving no allocatable bytes on
			// GPUs outside a force target.
			gpu.Capacity = 1
		}
	}
	for i := range snapshot.Instances {
		outside, overlapsTarget := false, false
		for gi, bytes := range snapshot.Instances[i].Vector {
			if bytes == 0 {
				continue
			}
			if keep[snapshot.GPUs[gi].UUID] {
				overlapsTarget = true
			} else {
				outside = true
			}
		}
		if outside {
			// Keep the full vector and active count for accounting. A force target
			// may evict a cross-GPU resident that occupies the requested GPU, but
			// must never evict a resident that uses only unrelated GPUs.
			if !overlapsTarget {
				snapshot.Instances[i].Protected = true
			}
			snapshot.Instances[i].LogicalID = "__manual-placement-outside-target__"
			snapshot.Instances[i].Signature = ProcessSignature{Weights: "manual-placement-outside-target"}
		}
	}
}

func restrictSnapshotForRequest(snapshot Snapshot, allowed []string, logical string) {
	keep := make(map[string]bool, len(allowed))
	for _, uuid := range allowed {
		keep[uuid] = true
	}
	for i := range snapshot.Instances {
		instance := &snapshot.Instances[i]
		if instance.LogicalID != logical {
			continue
		}
		for gi, bytes := range instance.Vector {
			if bytes > 0 && !keep[snapshot.GPUs[gi].UUID] {
				// A request override is not an implicit model move. Keep the
				// current logical instance protected while excluding it from reuse.
				instance.Protected = true
				break
			}
		}
	}
	restrictSnapshotToGPUs(snapshot, allowed)
}

func placementVectorMatchesGPUSet(snapshot Snapshot, vector []int64, allowed []string) bool {
	if !placementVectorWithin(snapshot, vector, allowed) {
		return false
	}
	selected := make(map[string]bool, len(allowed))
	for _, gpu := range allowed {
		selected[gpu] = true
	}
	for i, bytes := range vector {
		if (bytes > 0) != selected[snapshot.GPUs[i].UUID] {
			return false
		}
	}
	return true
}

func placementVectorWithin(snapshot Snapshot, vector []int64, allowed []string) bool {
	if len(vector) != len(snapshot.GPUs) {
		return false
	}
	keep := make(map[string]bool, len(allowed))
	for _, uuid := range allowed {
		if !snapshotHasGPU(snapshot, uuid) || keep[uuid] {
			return false
		}
		keep[uuid] = true
	}
	used := 0
	for i, bytes := range vector {
		if bytes > 0 {
			used++
			if !keep[snapshot.GPUs[i].UUID] {
				return false
			}
		}
	}
	return used >= 2
}

func victimIDs(decision Decision) []string {
	if decision.Action != ActionLoad || len(decision.Victims) == 0 {
		return nil
	}
	ids := make([]string, 0, len(decision.Victims))
	for _, victim := range decision.Victims {
		ids = append(ids, victim.LogicalID)
	}
	return ids
}
