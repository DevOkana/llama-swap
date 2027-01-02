package scheduler

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

// PlacementModel is the typed configuration for one canonical logical ID in
// placement mode. Request is the physical demand handed to the F1 planner; its
// LogicalID is forced to the map key. Protected keeps a resident out of
// automatic eviction by the planner.
type PlacementModel struct {
	Request     Request
	Protected   bool
	Policy      PlacementPolicy
	Slots       int
	LlamaServer bool
	// SavesContexts lets contexts that lose their slot be saved and restored.
	SavesContexts bool
	// ContextsInRAM is nil for a backend without the setting.
	ContextsInRAM *bool
	AwaitBackend  bool
	// MaxReplicas opts into a second replica of this logical model. Zero (or
	// one) is the legacy single-copy behavior; values above two are rejected
	// at EnablePlacement.
	MaxReplicas int
	// ReplicaMinSavings is the minimum measured ETA reduction required before
	// starting an opportunistic copy. ReplicaQueueThreshold enables an
	// override when enough requests are waiting.
	ReplicaSavingsExplicitZero bool
	ReplicaMinSavings          time.Duration
	ReplicaQueueAuto           bool
	ReplicaQueueThreshold      int
	ReplicaTTL                 time.Duration
	// ProactiveRequests opens the second copy before any request waits, once
	// the primary is full and granted this many inferences within
	// ProactiveWindow. Zero disables it.
	ProactiveRequests int
	ProactiveWindow   time.Duration
	// TTL is the idle time after the last completed request before this
	// model's instance may be unloaded automatically. Zero disables it and a
	// protected model is never unloaded by TTL.
	TTL time.Duration
	// UnloadTimeout is the graceful stop timeout used by an automatic TTL
	// unload. Zero means no grace.
	UnloadTimeout time.Duration
}

// replicaKeySuffix marks the private physical key of a second replica.
const replicaKeySuffix = "#replica"

const placementDemandTau = 120 * time.Second
const placementDemandRetentionWindow = 60 * time.Second

// PlacementConfig is the explicit opt-in for FIFO placement mode. It is
// installed with FIFO.EnablePlacement; production configuration is
// deliberately not wired yet, so legacy routers never see it.
//
// Clock and GPUs are injected so tests are deterministic. GPUs is a
// nonblocking callback: it runs on the scheduler's serialized event loop and
// its result is treated as immutable (the scheduler copies it). In placement
// mode every process ID is a physical key derived from a canonical ID (the
// canonical ID itself, or ReplicaKey for a second copy); Aliases maps client
// request names to canonical IDs.
type PlacementConfig struct {
	Models          map[string]PlacementModel
	Aliases         map[string]string
	Clock           func() time.Time
	GPUs            func() []GPU
	InstanceMemory  func() map[string]map[string]int64
	GPUStartBlocked func(modelID, gpuUUID string) bool
	EvictionPolicy  string
	// Adopts says that some processes may already run, because AdoptResidents
	// is about to account for them.
	Adopts            bool
	UtilizationMaxAge time.Duration
	// QueueTimeout bounds how long an admitted request may wait, including
	// its load time, before it is resolved with PlacementTimeoutError. Zero
	// disables the deadline.
	QueueTimeout time.Duration
	// StopTimeout bounds the synchronous stop of placement victims. Zero uses the default.
	StopTimeout time.Duration
	// MaxQueuedRequestsPerModel is the maximum number of requests that may
	// wait in the queue for a logical model, in addition to the active
	// concurrencyLimit * maxReplicas slots. Default 10; must be nonnegative.
	MaxQueuedRequestsPerModel int
	// EstimateReplicaETA overrides the pure default with an injected estimator.
	// It receives only scheduler-observed queue and service durations.
	EstimateReplicaETA func(active, queued, limit int, loadTime, serviceTime time.Duration) (primaryETA, replicaETA time.Duration, ok bool)
}

// placementResident is the scheduler's own accounting for one canonical ID. A
// load is recorded here before StartPlacement runs, so every serialized event
// after it sees the committed capacity. It stays recorded until OnSwapDone (or
// unload/shutdown) even when all its waiters cancel.
type placementResident struct {
	unknownHost         bool
	key                 string
	logicalID           string
	signature           ProcessSignature
	vector              []int64
	state               InstanceState
	protected           bool
	transitioning       bool
	committed           bool
	generation          uint64
	lifecycleGeneration uint64
	verifiedSlots       int
	pendingSlots        int
	capacityPending     bool
	capacityObserved    bool
	slotsWarned         bool
	lastActive          time.Time
	// ttlRetry postpones the next automatic unload after a stop that did not
	// settle, so an unreachable process cannot spin the placement timer.
	ttlRetry      time.Time
	loadStarted   time.Time
	draining      bool
	drainFor      string
	drainRetry    time.Time
	serviceTime   time.Duration
	serviceCount  int
	replicaReason Reason
	slots         []conversationSlot
}

type replicaTiming struct {
	load, service   time.Duration
	loads, services int
}

// placementClaim is the single FIFO request allowed to hold future capacity
// for a large load that cannot start yet (D06/D10/P06). It is logical only: it
// is never added to a Snapshot, so it neither consumes nor frees VRAM and can
// never make available bytes look positive.
type placementClaim struct {
	// respond identifies the owning request. Only requests with a reply
	// channel can own a claim, matching the deadline bookkeeping.
	respond chan HandlerResp
	// canonical is the owner's configured logical model.
	canonical string
	// need maps a GPU UUID to the bytes the owner's complete request vector
	// requires there. For single-GPU demand every viable alternative is kept,
	// because the owner may land on any one of them.
	need map[string]int64
}

type contextTransition struct {
	respond   chan HandlerResp
	residents []string
}

type placementServiceStart struct {
	physical string
	at       time.Time
}

// placementState is immutable config plus the mutable resident accounting. It
// is owned by FIFO and touched only on the serialized event loop.
type placementState struct {
	host        hostMemory
	cfg         PlacementConfig
	planner     PhysicalPlanner
	effects     PlacementEffects
	residents   map[string]*placementResident
	learned     map[learnedMemoryKey]int64
	demand      map[string]float64
	demandAt    map[string]time.Time
	unaccounted bool
	// claim is the one progressive-reservation owner. Only one request may
	// own a claim so two waiters can never reserve each other's GPUs.
	claim *placementClaim
	// logicalByPhysical maps every physical instance key back to its canonical
	// logical ID. It outlives a resident while served requests still finish.
	logicalByPhysical map[string]string
	// gpuOrder is the GPU UUID order frozen at EnablePlacement. Every later
	// snapshot is normalized to it so vectors recorded for one resident keep
	// their meaning even when the injected callback reorders its result.
	gpuOrder []string
	// deadlines maps an admitted request's reply channel to its absolute
	// placement deadline. Entries are deleted as soon as the request is
	// granted, errored or cancelled, so no waiter outlives its queue entry.
	deadlines          map[chan HandlerResp]placementDeadline
	arrivals           map[chan HandlerResp]time.Time
	contextTransitions map[string]contextTransition
	pendingEvictions   map[chan HandlerResp]bool
	stoppingVictims    map[string]bool
	placementRetryAt   time.Time
	timings            map[string]replicaTiming
	serviceStarts      map[string]placementServiceStart
	reads              map[string]promptReads
	slotFloor          map[string]float64
	families           map[string]map[uint64]promptFamily
	contexts           map[string]*contextStore
	moves              map[string]PlacementPolicy
	manualRequests     map[string]ManualRequestStatus
	manualRequestOrder []string
	proactive          map[string]*proactiveDemand
}

type learnedMemoryKey struct {
	signature ProcessSignature
	gpuUUID   string
}

// EnablePlacement opts an otherwise ordinary FIFO into placement mode. It is
// intentionally an explicit method rather than a config.yaml option: F2 is a
// first vertical slice and the legacy StartSwap scheduler stays the default.
func (s *FIFO) EnablePlacement(cfg PlacementConfig) error {
	if s.placement != nil {
		return fmt.Errorf("%s: placement already enabled", s.name)
	}
	effects, ok := s.effects.(PlacementEffects)
	if !ok {
		return fmt.Errorf("%s: placement requires Effects with StartPlacement", s.name)
	}
	if cfg.Clock == nil || cfg.GPUs == nil {
		return fmt.Errorf("%s: placement requires a clock and a GPU snapshot callback", s.name)
	}
	if len(cfg.Models) == 0 {
		return fmt.Errorf("%s: placement requires at least one canonical model", s.name)
	}
	if cfg.QueueTimeout < 0 {
		return fmt.Errorf("%s: placement queue timeout must not be negative", s.name)
	}
	if cfg.EvictionPolicy != "" && cfg.EvictionPolicy != "lru" && cfg.EvictionPolicy != "demand" {
		return fmt.Errorf("%s: placement eviction policy must be lru or demand", s.name)
	}
	if cfg.EvictionPolicy == "" {
		cfg.EvictionPolicy = "lru"
	}
	if cfg.MaxQueuedRequestsPerModel < 0 {
		return fmt.Errorf("%s: placement maximum queued requests must not be negative", s.name)
	}
	gpus := cfg.GPUs()
	if len(gpus) == 0 {
		return fmt.Errorf("%s: placement GPU snapshot has no GPUs", s.name)
	}
	gpuOrder := make([]string, len(gpus))
	seenGPU := make(map[string]bool, len(gpus))
	for i, gpu := range gpus {
		if gpu.UUID == "" {
			return fmt.Errorf("%s: placement GPU snapshot has an empty UUID", s.name)
		}
		if seenGPU[gpu.UUID] {
			return fmt.Errorf("%s: placement GPU snapshot has duplicate UUID %q", s.name, gpu.UUID)
		}
		seenGPU[gpu.UUID] = true
		gpuOrder[i] = gpu.UUID
	}

	for id, model := range cfg.Models {
		if id == "" {
			return fmt.Errorf("%s: placement canonical ID is empty", s.name)
		}
		if model.Request.LogicalID != "" && model.Request.LogicalID != id {
			return fmt.Errorf("%s: model %q request logical ID %q does not match canonical ID", s.name, id, model.Request.LogicalID)
		}
		if model.Request.Single < 0 {
			return fmt.Errorf("%s: model %q has negative single-GPU demand", s.name, id)
		}
		if model.Request.Single == 0 && model.Request.Split == nil {
			return fmt.Errorf("%s: model %q has no memory demand", s.name, id)
		}
		if model.Request.Split != nil {
			if len(model.Request.Split) != len(gpus) {
				return fmt.Errorf("%s: model %q split vector has %d entries, want %d", s.name, id, len(model.Request.Split), len(gpus))
			}
			positive := 0
			for _, bytes := range model.Request.Split {
				if bytes < 0 {
					return fmt.Errorf("%s: model %q split vector has a negative entry", s.name, id)
				}
				if bytes > 0 {
					positive++
				}
			}
			if positive < 2 {
				return fmt.Errorf("%s: model %q split vector must span at least two GPUs", s.name, id)
			}
		}
		if model.MaxReplicas < 0 || model.MaxReplicas > 2 {
			return fmt.Errorf("%s: model %q MaxReplicas %d is not 0, 1, or 2", s.name, id, model.MaxReplicas)
		}
		if model.TTL < 0 {
			return fmt.Errorf("%s: model %q TTL must not be negative", s.name, id)
		}
		if model.UnloadTimeout < 0 {
			return fmt.Errorf("%s: model %q unload timeout must not be negative", s.name, id)
		}
		if model.ReplicaMinSavings < 0 || model.ReplicaQueueThreshold < 0 || model.ReplicaTTL < 0 {
			return fmt.Errorf("%s: model %q replica savings, queue threshold, and TTL must not be negative", s.name, id)
		}
	}
	for alias, canonical := range cfg.Aliases {
		if alias == "" || canonical == "" {
			return fmt.Errorf("%s: placement alias has an empty alias or canonical ID", s.name)
		}
		if _, ok := cfg.Models[canonical]; !ok {
			return fmt.Errorf("%s: alias %q targets unknown canonical ID %q", s.name, alias, canonical)
		}
		if _, isCanonical := cfg.Models[alias]; isCanonical {
			return fmt.Errorf("%s: alias %q collides with a canonical ID", s.name, alias)
		}
	}
	for id, model := range cfg.Models {
		if model.MaxReplicas < 2 {
			continue
		}
		replica := ReplicaKey(id)
		if _, ok := cfg.Models[replica]; ok {
			return fmt.Errorf("%s: replica key %q for model %q collides with a canonical ID", s.name, replica, id)
		}
		if _, ok := cfg.Aliases[replica]; ok {
			return fmt.Errorf("%s: replica key %q for model %q collides with an alias", s.name, replica, id)
		}
	}

	p := &placementState{
		cfg:                cfg,
		planner:            PhysicalPlanner{UtilizationMaxAge: cfg.UtilizationMaxAge, EvictionPolicy: cfg.EvictionPolicy},
		effects:            effects,
		residents:          make(map[string]*placementResident),
		learned:            make(map[learnedMemoryKey]int64),
		demand:             make(map[string]float64),
		demandAt:           make(map[string]time.Time),
		logicalByPhysical:  make(map[string]string),
		gpuOrder:           gpuOrder,
		deadlines:          make(map[chan HandlerResp]placementDeadline),
		arrivals:           make(map[chan HandlerResp]time.Time),
		contextTransitions: make(map[string]contextTransition),
		pendingEvictions:   make(map[chan HandlerResp]bool),
		stoppingVictims:    make(map[string]bool),
		timings:            make(map[string]replicaTiming),
		serviceStarts:      make(map[string]placementServiceStart),
		reads:              make(map[string]promptReads),
		slotFloor:          make(map[string]float64),
		families:           make(map[string]map[uint64]promptFamily),
		contexts:           make(map[string]*contextStore),
		moves:              make(map[string]PlacementPolicy),
		manualRequests:     make(map[string]ManualRequestStatus),
		proactive:          make(map[string]*proactiveDemand),
	}
	s.placement = p

	// Any process already running when placement is enabled lacks verifiable
	// physical accounting: the scheduler cannot know its VRAM vector. Reject
	// every non-stopped process, even one whose ID maps to a configured model,
	// instead of seeding a nil vector that would poison later plans.
	for id, state := range s.physicalRunningModels() {
		if stoppedProcess(state) || cfg.Adopts {
			continue
		}
		s.placement = nil
		return fmt.Errorf("%s: unaccounted running model %q in placement mode", s.name, id)
	}
	return nil
}

// canonical resolves a request model ID to its configured canonical ID. An
// unknown ID must never be served in opt-in mode: that would be an
// unaccounted model.
func (p *placementState) canonical(modelID string) string {
	if _, ok := p.cfg.Models[modelID]; ok {
		return modelID
	}
	if canonical, ok := p.cfg.Aliases[modelID]; ok {
		return canonical
	}
	return ""
}

// gpuSnapshot reads the injected callback and normalizes its result to the
// UUID order frozen at EnablePlacement. ok is false when the inventory no
// longer matches: an empty, missing, changed or duplicate ID. Callers must not
// plan, grant or launch on an invalid inventory.
func (p *placementState) gpuSnapshot() ([]GPU, bool) {
	gpus := p.cfg.GPUs()
	if len(gpus) != len(p.gpuOrder) {
		return nil, false
	}
	byUUID := make(map[string]GPU, len(gpus))
	for _, gpu := range gpus {
		if gpu.UUID == "" {
			return nil, false
		}
		if _, duplicate := byUUID[gpu.UUID]; duplicate {
			return nil, false
		}
		byUUID[gpu.UUID] = gpu
	}
	ordered := make([]GPU, len(p.gpuOrder))
	for i, uuid := range p.gpuOrder {
		gpu, ok := byUUID[uuid]
		if !ok {
			return nil, false
		}
		ordered[i] = gpu
	}
	return ordered, true
}

// placementRunningModels is the optional Effects extension used in placement
// mode. The router's public RunningModels list hides replica processes, so a
// placement-aware router reports the complete physical set here instead.
type placementRunningModels interface {
	PlacementRunningModels() map[string]process.ProcessState
}

// physicalRunningModels prefers the placement-aware snapshot and falls back to
// the public list for routers that do not implement it.
func (s *FIFO) physicalRunningModels() map[string]process.ProcessState {
	if provider, ok := s.effects.(placementRunningModels); ok {
		return provider.PlacementRunningModels()
	}
	return s.effects.RunningModels()
}

// reqCancelled reports whether the caller has gone away. A nil context is
// treated as live because it can never be cancelled.
func reqCancelled(req HandlerReq) bool {
	done := reqDone(req)
	if done == nil {
		return false
	}
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// onRequestPlacement runs the placement decision tree on the serialized event
// loop. It reuses FIFO's queue, active swaps, generation counter, in-flight
// counts, grants and admission handshake.
func (s *FIFO) onRequestPlacement(req HandlerReq) {
	s.tryPlacement(req, false)
}

func (s *FIFO) hasReadyCopy(canonical string) bool {
	for _, resident := range s.placement.residents {
		if resident.logicalID == canonical && (resident.state == InstanceReady || resident.state == InstanceSaturated) {
			return true
		}
	}
	return false
}

// sparePlacementError is spareLoadError for GPU placement: the plan must be a
// direct load of the model's first copy.
func (s *FIFO) sparePlacementError(req HandlerReq, canonical string) error {
	p := s.placement
	if len(s.active) > 0 || len(p.pendingEvictions) > 0 || len(p.moves) > 0 {
		return fmt.Errorf("%w: %s", swaputil.ErrLoadInProgress, canonical)
	}
	now := p.cfg.Clock()
	s.reconcileResidents(now)
	refused := fmt.Errorf("%w: %s", swaputil.ErrNoSpareMemory, canonical)
	if len(s.queued) > 0 || p.unaccounted || s.residentCount(canonical) > 0 {
		return refused
	}
	decision, inventoryOK := s.placementPlanForRequest(req, canonical, now)
	if !inventoryOK || !s.directLoad(decision, canonical) {
		return refused
	}
	return nil
}

// refuseWaiter answers an admitted request with err and gives back everything
// it held.
func (s *FIFO) refuseWaiter(req HandlerReq, canonical string, err error) {
	s.forgetPlacementDeadline(req)
	s.releaseContextTransition(req)
	s.release(canonical)
	s.updateManualRequest(req, "error", "", err.Error())
	s.effects.GrantError(req, err)
}

// tryPlacement resolves identity, reserves one serving slot, then plans. When
// alreadyAdmitted is true the slot was reserved by an earlier queue insertion
// and must not be reserved again.
func (s *FIFO) tryPlacement(req HandlerReq, alreadyAdmitted bool) {
	p := s.placement
	// Keep the current head's future capacity current before a newcomer is
	// planned: a request queued earlier must not lose a GPU that just became
	// available to it.
	s.ensurePlacementClaim(p.cfg.Clock())
	canonical := p.canonical(req.Model)
	if canonical == "" {
		if alreadyAdmitted {
			s.grantError(req, ErrModelNotFound)
		} else {
			s.rejectAdmission(req, ErrModelNotFound)
		}
		return
	}
	if req.NoStart && !alreadyAdmitted && !s.hasReadyCopy(canonical) {
		s.rejectAdmission(req, fmt.Errorf("%w: %s", swaputil.ErrModelNotLoaded, req.Model))
		return
	}
	if req.SpareOnly && !alreadyAdmitted {
		if err := s.sparePlacementError(req, canonical); err != nil {
			s.rejectAdmission(req, err)
			return
		}
	}
	if !alreadyAdmitted {
		if !s.admitCanonical(req, canonical) {
			return
		}
		s.recordPlacementDeadline(req, p.cfg.Clock())
		if p.cfg.EvictionPolicy == "demand" {
			s.recordPlacementDemand(canonical, p.cfg.Clock())
		}
	}
	if req.RequestID != "" {
		if _, exists := p.manualRequests[req.RequestID]; !exists {
			p.manualRequestOrder = append(p.manualRequestOrder, req.RequestID)
		}
		p.manualRequests[req.RequestID] = ManualRequestStatus{ID: req.RequestID, Revision: req.Revision, Model: req.Model, Client: req.Client, State: "pending"}
		s.pruneManualRequestHistory()
	}
	// The caller may have disconnected right after admission, before a
	// delayed OnCancel reaches the scheduler. Drop it now instead of holding
	// its slot or starting work for nobody.
	if reqCancelled(req) {
		s.logger.Debugf("%s: dropping cancelled request for %s after admission", s.name, canonical)
		s.forgetPlacementDeadline(req)
		s.releaseContextTransition(req)
		s.release(canonical)
		s.updateManualRequest(req, "cancelled", "", "client cancelled before dispatch")
		return
	}
	if _, moving := p.moves[canonical]; moving {
		s.enqueue(req)
		return
	}
	if len(s.queued) > 0 {
		s.enqueue(req)
		s.drainQueuePlacement()
		return
	}

	now := p.cfg.Clock()
	s.reconcileResidents(now)
	if p.unaccounted {
		s.logger.Debugf("%s: queuing request for %s (unaccounted resident, deferring)", s.name, canonical)
		s.enqueue(req)
		return
	}
	if wait, handled := s.prepareContextTransition(req, canonical, now); handled {
		if wait {
			s.enqueue(req)
		}
		return
	}

	decision, inventoryOK := s.placementPlanForRequest(req, canonical, now)
	if !inventoryOK {
		s.logger.Debugf("%s: queuing request for %s (GPU inventory changed since enable)", s.name, canonical)
		s.enqueue(req)
		return
	}
	if s.resolvePlacement(req, canonical, decision, now, len(s.queued) == 0) {
		s.updateManualWait(req, decision.Instance, decision)
		empty := len(s.queued) == 0
		s.enqueue(req)
		drained := s.reconcileReplicaDrains(now)
		if empty {
			s.ensurePlacementClaim(now)
		}
		if drained {
			s.drainQueuePlacement()
		}
	} else {
		s.releaseContextTransition(req)
	}
}

// resolvePlacement coalesces a request onto an in-flight load while that
// physical instance has spare concurrency, otherwise it acts on the plan. A
// ready spare is always acted on first: reuse is not blocked by another copy
// that is still loading. It reports whether req must stay queued.
func (s *FIFO) resolvePlacement(req HandlerReq, canonical string, decision Decision, now time.Time, allowReplica bool) bool {
	if s.expiredPlacementWaiter(req, now) {
		return false
	}
	// Reached with another plan only when the first load failed and is retried.
	if req.SpareOnly && !s.directLoad(decision, canonical) {
		s.refuseWaiter(req, canonical, fmt.Errorf("%w: %s", swaputil.ErrNoSpareMemory, canonical))
		return false
	}
	if decision.Action != ActionReuse {
		// A request may only ride a load planned for the same context. Joining
		// a different one would serve it with the wrong context, and the
		// resident must not be changed in place.
		if sw, physical := s.placementLoadFor(canonical, decision.Instance); sw != nil && sw.placement.Context == decision.Context && s.requestCanJoinLoad(req, sw, physical, canonical) {
			if s.canJoinPlacementLoad(sw, physical, canonical) {
				s.logger.Debugf("%s: coalescing request for %s onto load %s (%d waiters)", s.name, canonical, physical, len(sw.waiters)+1)
				sw.waiters = append(sw.waiters, req)
				return false
			}
			s.logger.Debugf("%s: queuing request for %s (load %s at concurrency limit)", s.name, canonical, physical)
			return true
		}
	}
	return s.applyPlacementDecision(req, canonical, decision, now, allowReplica)
}

// applyPlacementDecision acts on a fresh plan and reports whether the request
// stays in (or returns to) the queue. Eviction plans run through
// applyPlacementEviction; direct single-GPU and split plans are committed here
// as one complete vector.
func (s *FIFO) applyPlacementDecision(req HandlerReq, canonical string, decision Decision, now time.Time, allowReplica bool) bool {
	if reqCancelled(req) {
		s.logger.Debugf("%s: dropping cancelled request for %s before placement action", s.name, canonical)
		s.forgetPlacementDeadline(req)
		s.release(canonical)
		s.updateManualRequest(req, "cancelled", "", "client cancelled before placement action")
		return false
	}
	if s.placementClaimBlocks(req, decision) {
		s.logger.Debugf("%s: queuing %s (GPU reserved by the head request's claim)", s.name, canonical)
		return true
	}
	switch decision.Action {
	case ActionReuse:
		physical := decision.Instance
		if physical == "" {
			physical = canonical
		}
		if s.placementVictimizes(physical) {
			return true
		}
		if _, ok := s.placement.residents[physical]; !ok {
			s.logger.Debugf("%s: queuing %s (reuse target %s has no resident)", s.name, canonical, physical)
			return true
		}
		if s.inFlight[physical] >= s.instanceCapacity(canonical, physical) {
			s.logger.Debugf("%s: queuing %s (instance %s at concurrency limit)", s.name, canonical, physical)
			return true
		}
		s.grantPhysical(req, physical, canonical)
		return false
	case ActionLoad:
		if s.cfg.SerialLoads && len(s.active) > 0 && placementVectorBytes(decision.Vector) > 2048*(1<<20) {
			return true
		}
		model := s.placement.cfg.Models[canonical]
		if evictionLoad(decision, model) {
			return s.applyPlacementEviction(req, canonical, decision, now)
		}
		if directSingleLoad(decision) {
			secondCopy := s.residentCount(canonical) > 0
			physical := s.replicaKeyForLoad(canonical)
			if physical == "" {
				s.logger.Debugf("%s: queuing %s (replica budget exhausted)", s.name, canonical)
				return true
			}
			if secondCopy && !allowReplica {
				s.logger.Debugf("%s: deferring replica for %s behind older queued demand", s.name, canonical)
				return true
			}
			s.startPlacementLoad(req, canonical, physical, decision, now)
			return false
		}
		if directSplitLoad(decision, model) {
			if _, loading := s.active[canonical]; loading || s.residentCount(canonical) > 0 {
				s.logger.Debugf("%s: queuing %s (a copy is already loading or resident)", s.name, canonical)
				return true
			}
			s.startPlacementLoad(req, canonical, canonical, decision, now)
			return false
		}
		s.logger.Debugf("%s: queuing %s (%s)", s.name, canonical, decision.Reason)
		return true
	case ActionWait:
		if decision.Reason == ReasonHostMemory {
			s.armPlacementRetry(now)
			return true
		}
		s.maybeDrainReplicaFor(canonical, req.ContextTokens, now)
		s.logger.Debugf("%s: queuing %s (%s)", s.name, canonical, decision.Reason)
		return true
	case ActionReject:
		err := PlacementDecisionError{Model: canonical, Reason: decision.Reason, Detail: decision.Detail}
		s.refuseWaiter(req, canonical, err)
		return false
	default:
		return true
	}
}

// startPlacementLoad records the loading instance inside the serialized cycle
// before launching the effect. A canceling last waiter does not remove it: it
// is kept until OnSwapDone, unload or shutdown completes the generation.
func (s *FIFO) startPlacementLoad(req HandlerReq, canonical, physical string, decision Decision, now time.Time) {
	s.startPlacementLoadWaiters([]HandlerReq{req}, canonical, physical, decision, now)
}

// startPlacementLoadWaiters is startPlacementLoad for a group of waiters that
// already hold their logical reservations (a fanout attaches several). Every
// waiter is kept verbatim so its context and deadline survive the load.
func (s *FIFO) startPlacementLoadWaiters(waiters []HandlerReq, canonical, physical string, decision Decision, now time.Time) {
	p := s.placement
	s.nextGeneration++
	var retries uint8
	for _, waiter := range waiters {
		if waiter.placementRetries > retries {
			retries = waiter.placementRetries
		}
	}
	sw := &activeSwap{
		modelID:          physical,
		generation:       s.nextGeneration,
		placementRetries: retries,
		waiters:          append([]HandlerReq(nil), waiters...),
		placement:        &decision,
	}
	s.active[physical] = sw
	model := p.cfg.Models[canonical]
	signature := model.Request.Signature
	signature.Context = decision.Context
	p.residents[physical] = &placementResident{
		unknownHost:         p.host.peaks[canonical][signature.Context] == 0,
		key:                 physical,
		logicalID:           canonical,
		signature:           signature,
		vector:              append([]int64(nil), decision.Vector...),
		state:               InstanceLoading,
		protected:           model.Protected,
		committed:           true,
		generation:          sw.generation,
		lifecycleGeneration: sw.generation,
		capacityPending:     model.AwaitBackend,
		lastActive:          now,
		loadStarted:         now,
		replicaReason:       decision.ReplicaReason,
	}
	p.logicalByPhysical[physical] = canonical
	s.logger.Debugf("%s: starting placement load for %s as %s on %v (generation %d)", s.name, canonical, physical, decision.GPUs, sw.generation)
	sw.cancel = p.effects.StartPlacement(physical, sw.generation, decision)
}

// reconcileResidents drops residents whose processes stopped and accounts for
// residents that appeared through an effect outside this scheduler. A running
// process that maps to no configured canonical ID is flagged so new loads are
// deferred instead of overcommitting VRAM. A known resident that is no longer
// ready when not committed also triggers unaccounted.
//
// Per-resident rules (skip committed entirely):
//   - Delete ONLY when ModelState returns ok and state is Stopped or Shutdown.
//   - If ModelState returns !ok or state != Ready, mark unaccounted (do not delete).
func (s *FIFO) reconcileResidents(now time.Time) {
	p := s.placement
	p.unaccounted = false

	for id, resident := range p.residents {
		if resident.committed {
			continue
		}
		state, ok := s.effects.ModelState(id)
		if ok && (state == process.StateStopped || state == process.StateShutdown) {
			delete(p.residents, id)
			if s.inFlight[id] == 0 {
				delete(p.logicalByPhysical, id)
			}
		} else if !ok || state != process.StateReady {
			p.unaccounted = true
		}
	}

	for id := range s.physicalRunningModels() {
		if _, known := p.residents[id]; known {
			continue
		}
		canonical := p.canonical(id)
		if canonical == "" {
			p.unaccounted = true
			continue
		}
		if _, ok := p.residents[canonical]; !ok {
			p.unaccounted = true
		}
	}
}

func (s *FIFO) recordPlacementDemand(modelID string, now time.Time) {
	p := s.placement
	p.demand[modelID] = p.modelDemand(modelID, now) + 1
	p.demandAt[modelID] = now
}

func (p *placementState) modelDemand(modelID string, now time.Time) float64 {
	demand := p.demand[modelID]
	at := p.demandAt[modelID]
	if demand <= 0 || at.IsZero() || !now.After(at) {
		return demand
	}
	return demand * math.Exp(-float64(now.Sub(at))/float64(placementDemandTau))
}

func (s *FIFO) placementWaitAge(req HandlerReq, now time.Time) time.Duration {
	if s.placement == nil || req.Respond == nil {
		return 0
	}
	arrival, ok := s.placement.arrivals[req.Respond]
	if !ok {
		return 0
	}
	age := now.Sub(arrival)
	if age < 0 {
		return 0
	}
	return age
}

func (s *FIFO) OnPlacementInventoryChanged() {
	if s.placement == nil {
		return
	}
	defer s.startProactiveReplicas()
	offline := make(map[string]bool)
	for _, gpu := range s.placement.cfg.GPUs() {
		if gpu.Offline {
			offline[gpu.UUID] = true
		}
	}
	if len(offline) == 0 {
		s.drainQueuePlacement()
		return
	}
	affected := func(vector []int64) bool {
		for i, bytes := range vector {
			if bytes > 0 && i < len(s.placement.gpuOrder) && offline[s.placement.gpuOrder[i]] {
				return true
			}
		}
		return false
	}
	for id, swap := range maps.Clone(s.active) {
		if swap.placement == nil || !affected(swap.placement.Vector) {
			continue
		}
		swap.cancel()
		delete(s.active, id)
		logical := s.logicalForKey(id)
		for _, waiter := range swap.waiters {
			err := PlacementDecisionError{Model: logical, Reason: ReasonGPUOffline, Detail: "assigned GPU went offline while the model was loading"}
			s.refuseWaiter(waiter, logical, err)
		}
		s.effects.StopProcesses(s.placement.stopTimeout(), []string{id})
		state, ok := s.effects.ModelState(id)
		if !ok || state == process.StateStopped || state == process.StateShutdown {
			delete(s.placement.residents, id)
		} else if resident := s.placement.residents[id]; resident != nil {
			resident.state, resident.committed, resident.protected = InstanceLoading, true, true
		}
	}
	for id, resident := range maps.Clone(s.placement.residents) {
		if !affected(resident.vector) {
			continue
		}
		s.effects.StopProcesses(s.placement.stopTimeout(), []string{id})
		state, ok := s.effects.ModelState(id)
		if !ok || state == process.StateStopped || state == process.StateShutdown {
			delete(s.placement.residents, id)
			continue
		}
		resident.state, resident.committed, resident.protected = InstanceLoading, true, true
	}
	s.drainQueuePlacement()
}

func (s *FIFO) placementQueueDemand(canonical string, current *HandlerReq) int {
	now := s.placement.cfg.Clock()
	queued := 0
	currentQueued := false
	for _, req := range s.queued {
		if s.placement.canonical(req.Model) != canonical || reqCancelled(req) {
			continue
		}
		if deadline, ok := s.placementDeadlineFor(req); ok && !now.Before(deadline.at) {
			continue
		}
		queued++
		if current != nil && req.Respond == current.Respond {
			currentQueued = true
		}
	}
	if current != nil && !currentQueued && !reqCancelled(*current) {
		if deadline, ok := s.placementDeadlineFor(*current); !ok || now.Before(deadline.at) {
			queued++
		}
	}
	return queued
}

// placementVictimizes reports whether an already committed plan would stop the
// resident a reuse decision wants to serve. No live request may be granted to
// a victim of another load.
func (s *FIFO) placementVictimizes(instanceKey string) bool {
	if instanceKey == "" {
		return false
	}
	if s.placement.stoppingVictims[instanceKey] {
		return true
	}
	for _, sw := range s.active {
		if sw.placement == nil {
			continue
		}
		for _, victim := range sw.placement.Victims {
			if victim.Instance == instanceKey {
				return true
			}
		}
	}
	return false
}

// admitCanonical is the placement equivalent of admit, keyed by canonical ID
// so aliases share one logical admission cap. The cap covers every permitted
// copy; per-process limits are enforced when a request is granted.
func (s *FIFO) admitCanonical(req HandlerReq, canonical string) bool {
	if s.reserved[canonical] >= s.logicalLimit(canonical) {
		// A retry can arrive before OnCancel frees the place of the caller that left.
		for _, gone := range s.cancelledWaiters(canonical) {
			s.onCancelPlacement(gone)
		}
	}
	if s.reserved[canonical] >= s.logicalLimit(canonical) {
		s.rejectAdmission(req, swaputil.ConcurrencyLimitError{})
		return false
	}
	if !sendAdmission(req, nil) {
		return false
	}
	s.reserved[canonical]++
	return true
}

// cancelledWaiters lists the disconnected callers still holding an admission
// for canonical, whether queued or waiting for a load.
func (s *FIFO) cancelledWaiters(canonical string) []HandlerReq {
	var gone []HandlerReq
	collect := func(waiters []HandlerReq) {
		for _, req := range waiters {
			if reqCancelled(req) && s.placement.canonical(req.Model) == canonical {
				gone = append(gone, req)
			}
		}
	}
	collect(s.queued)
	for _, sw := range s.active {
		collect(sw.waiters)
	}
	return gone
}

// instanceCapacity is physical execution capacity; physical is reserved for
// per-generation backend measurements. Administrative admission remains separate.
func (s *FIFO) instanceCapacity(canonical, physical string) int {
	limit := s.limit(canonical)
	model := s.placement.cfg.Models[canonical]
	slots := model.Slots
	if resident := s.placement.residents[physical]; resident != nil {
		if resident.capacityPending {
			slots = 1
		} else if resident.verifiedSlots > 0 {
			slots = resident.verifiedSlots
		}
	}
	if slots <= 0 {
		if !model.LlamaServer {
			return limit
		}
		slots = 1
	}
	if slots < limit {
		return slots
	}
	return limit
}

// OnInstanceCapacity applies a late discovery only to the same ready generation.
func (s *FIFO) OnInstanceCapacity(modelID string, generation uint64, slots int) {
	if s.placement == nil || generation == 0 || slots < 0 {
		return
	}
	resident := s.placement.residents[modelID]
	if resident == nil || resident.lifecycleGeneration != generation {
		s.logger.Debugf("%s: ignoring stale capacity for %s generation %d", s.name, modelID, generation)
		return
	}
	if resident.state == InstanceLoading && resident.committed {
		resident.pendingSlots = slots
		resident.capacityObserved = true
		return
	}
	if resident.state != InstanceReady || resident.committed {
		return
	}
	before := s.instanceCapacity(resident.logicalID, modelID)
	resident.capacityPending = false
	if slots > 0 {
		s.setVerifiedSlots(resident, slots)
	}
	if s.instanceCapacity(resident.logicalID, modelID) > before {
		s.drainQueuePlacement()
	}
	s.startProactiveReplicas()
}

func (s *FIFO) setVerifiedSlots(resident *placementResident, slots int) {
	if !resident.slotsWarned {
		configured := s.placement.cfg.Models[resident.logicalID].Slots
		if configured > 0 && configured != slots {
			s.logger.Warnf("%s: backend slots for %s differ from config: %d versus %d", s.name, resident.key, slots, configured)
			resident.slotsWarned = true
		}
	}
	resident.verifiedSlots = slots
}

// logicalLimit is the admission cap for a logical ID: the configured
// per-process concurrency limit times the number of permitted copies, plus
// the per-model queue allowance. The multiplication is clamped so a doubled
// limit cannot overflow.
func (s *FIFO) logicalLimit(canonical string) int {
	limit := s.limit(canonical)
	replicas := s.replicaCopies(canonical)
	maxQueued := s.placement.cfg.MaxQueuedRequestsPerModel
	if limit > math.MaxInt/replicas {
		return math.MaxInt
	}
	totalActive := limit * replicas
	if maxQueued > math.MaxInt-totalActive {
		return math.MaxInt
	}
	return totalActive + maxQueued
}

// placementLoadFor returns an in-flight placement load for a logical ID,
// preferring preferred when it names one. Primary is checked before secondary.
func (s *FIFO) placementLoadFor(canonical, preferred string) (*activeSwap, string) {
	keys := []string{canonical}
	if s.replicaCopies(canonical) == 2 {
		keys = append(keys, ReplicaKey(canonical))
	}
	if preferred != "" {
		keys = append([]string{preferred}, keys...)
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		if sw, ok := s.active[key]; ok && sw.placement != nil {
			if resident := s.placement.residents[key]; resident != nil && resident.draining {
				continue
			}
			return sw, key
		}
	}
	return nil, ""
}

// canJoinPlacementLoad reports whether one more waiter can still be granted by
// this physical instance without exceeding its per-process limit.
func (s *FIFO) canJoinPlacementLoad(sw *activeSwap, physical, canonical string) bool {
	return s.inFlight[physical]+len(sw.waiters) < s.instanceCapacity(canonical, physical)
}

func (s *FIFO) requestCanJoinLoad(req HandlerReq, sw *activeSwap, physical, canonical string) bool {
	if sw == nil || sw.placement == nil {
		return false
	}
	return s.requestCanUsePlacement(req, canonical, physical, sw.placement.Vector)
}

func (s *FIFO) requestCanUsePlacement(req HandlerReq, canonical, physical string, vector []int64) bool {
	policy := s.placement.cfg.Models[canonical].Policy
	if req.PlacementMode != "" {
		policy = PlacementPolicy{Mode: req.PlacementMode, GPUs: req.GPUUUIDs}
	}
	if policy.Mode == "" || policy.Mode == "auto" || policy.Mode == "prefer" {
		return true
	}
	switch policy.Mode {
	case "instance":
		return len(policy.GPUs) == 1 && policy.GPUs[0] == physical
	case "force":
		if len(policy.GPUs) != 1 || len(vector) != len(s.placement.gpuOrder) {
			return false
		}
		for i, bytes := range vector {
			if bytes > 0 && s.placement.gpuOrder[i] != policy.GPUs[0] {
				return false
			}
		}
		return positiveVectorEntries(vector) == 1
	case "split":
		if len(vector) != len(s.placement.gpuOrder) {
			return false
		}
		for i, bytes := range vector {
			if bytes > 0 && !slices.Contains(policy.GPUs, s.placement.gpuOrder[i]) {
				return false
			}
		}
		return positiveVectorEntries(vector) >= 2
	default:
		return false
	}
}

// logicalForKey resolves a physical key to its canonical logical ID. The map is
// kept past resident removal while served requests are still in flight.
func (s *FIFO) logicalForKey(physical string) string {
	p := s.placement
	if logical, ok := p.logicalByPhysical[physical]; ok {
		return logical
	}
	if resident := p.residents[physical]; resident != nil && resident.logicalID != "" {
		return resident.logicalID
	}
	if canonical := p.canonical(physical); canonical != "" {
		return canonical
	}
	return physical
}

// grantPhysical hands req to one physical instance. The reservation is keyed by
// the logical ID; in-flight accounting is per process so each replica observes
// its own concurrency limit. The original HandlerReq reaches GrantServe
// unchanged, preserving alias context and response channel.
func (s *FIFO) grantPhysical(req HandlerReq, physical, canonical string) {
	if s.expiredPlacementWaiter(req, s.placement.cfg.Clock()) {
		return
	}
	if reqCancelled(req) {
		s.logger.Debugf("%s: dropping cancelled request for %s before grant", s.name, canonical)
		s.forgetPlacementDeadline(req)
		s.release(canonical)
		return
	}
	if err := swaputil.SetReqData(req.Ctx, "fifo_priority", strconv.Itoa(s.cfg.Priority[canonical])); err != nil {
		s.logger.Debugf("failed to set fifo_priority metadata: %v", err)
	}
	req.Slot, req.Move = s.takeSlot(req, physical, canonical)
	if s.effects.GrantServe(req, physical) {
		s.inFlight[physical]++
		if req.Inference {
			s.placement.serviceStarts[req.RequestID] = placementServiceStart{physical: physical, at: s.placement.cfg.Clock()}
			s.recordProactiveGrant(canonical, physical)
		}
		s.placement.logicalByPhysical[physical] = canonical
		s.updateManualRequest(req, "active", physical, "dispatched")
	} else {
		s.freeSlot(physical, req.RequestID)
		s.release(canonical)
		s.updateManualRequest(req, "cancelled", "", "client disconnected before dispatch")
	}
	s.forgetPlacementDeadline(req)
}

// drainQueuePlacement recomputes every plan against a fresh snapshot instead
// of trusting the one that queued the request. Serialization is preserved:
// loads started early in the drain are visible to later requests.
func (s *FIFO) drainQueuePlacement() {
	p := s.placement
	s.syncPlacementClaim()
	if len(s.queued) == 0 {
		p.placementRetryAt = time.Time{}
		now := s.placement.cfg.Clock()
		s.reconcileReplicaDrains(now)
		s.startPendingMoves(now)
		return
	}
	now := s.placement.cfg.Clock()
	s.reconcileResidents(now)

	pending := append([]HandlerReq(nil), s.queued...)
	var remaining []HandlerReq
	transitionBarrier := make(map[string]bool)
	transitionOwners := make(map[string]HandlerReq)
	for _, req := range pending {
		canonical := s.placement.canonical(req.Model)
		if canonical == "" || reqCancelled(req) {
			continue
		}
		if deadline, ok := s.placementDeadlineFor(req); ok && !now.Before(deadline.at) {
			continue
		}
		if len(s.incompatiblePlacementResidents(req, canonical)) == 0 {
			continue
		}
		if _, hasOwner := transitionOwners[canonical]; !hasOwner {
			transitionOwners[canonical] = req
		}
	}
	for canonical, owner := range transitionOwners {
		if transition, ok := s.placement.contextTransitions[canonical]; ok && transition.respond != owner.Respond {
			transition.respond = owner.Respond
			s.placement.contextTransitions[canonical] = transition
		}
	}
	drained := s.reconcileReplicaDrains(now)
	queueChanged := false
	for index, req := range pending {
		// A blocked request leaves the logical queue unchanged. Rebuild the live
		// view only after a request leaves it, avoiding a full suffix copy for
		// every waiter in a blocked pass.
		if queueChanged {
			s.queued = append(append(s.queued[:0], remaining...), pending[index:]...)
			drained = s.reconcileReplicaDrains(now) || drained
			s.syncPlacementClaim()
			s.ensurePlacementClaim(now)
			queueChanged = false
		}
		canonical := s.placement.canonical(req.Model)
		// A delayed OnCancel must not let a dead caller be admitted from the
		// queue or start a load. Release its slot exactly once here.
		if reqCancelled(req) {
			s.logger.Debugf("%s: dropping cancelled queued request for %s", s.name, req.Model)
			s.forgetPlacementDeadline(req)
			s.releasePlacementClaim(req)
			s.releaseContextTransition(req)
			if canonical != "" {
				s.release(canonical)
			}
			s.updateManualRequest(req, "cancelled", "", "client cancelled while queued")
			queueChanged = true
			continue
		}
		if s.expiredPlacementWaiter(req, now) {
			s.releasePlacementClaim(req)
			s.releaseContextTransition(req)
			queueChanged = true
			continue
		}
		if s.placement.pendingEvictions[req.Respond] {
			remaining = append(remaining, req)
			continue
		}
		if canonical == "" {
			s.forgetPlacementDeadline(req)
			s.releasePlacementClaim(req)
			s.grantError(req, ErrModelNotFound)
			queueChanged = true
			continue
		}
		if transitionBarrier[canonical] {
			remaining = append(remaining, req)
			continue
		}
		// A confirmed move is an operator-controlled drain/reload transaction.
		// New inference for this logical model waits until the replacement is
		// ready instead of being served by a fallback placement mid-move.
		if _, moving := s.placement.moves[canonical]; moving {
			remaining = append(remaining, req)
			continue
		}
		if s.placement.unaccounted {
			s.armPlacementRetry(now)
			remaining = append(remaining, req)
			continue
		}
		transition, transitioning := s.placement.contextTransitions[canonical]
		ownsTransition := transitioning && transition.respond == req.Respond
		needsTransition := len(s.incompatiblePlacementResidents(req, canonical)) > 0
		if wait, handled := s.prepareContextTransition(req, canonical, now); handled {
			if wait {
				remaining = append(remaining, req)
				transitionBarrier[canonical] = true
			} else {
				queueChanged = true
			}
			continue
		}
		decision, inventoryOK := s.placementPlanForRequest(req, canonical, now)
		if req.RequestID != "" {
			destination := strings.Join(decision.GPUs, ",")
			if decision.Action == ActionReuse {
				destination = decision.Instance
			}
			s.updateManualWait(req, destination, decision)
		}
		if !inventoryOK {
			s.armPlacementRetry(now)
			remaining = append(remaining, req)
			continue
		}
		if s.placementClaimOwns(req) {
			s.refreshPlacementClaim(req, decision)
		}
		// Once an older request remains queued, a later request must not jump
		// ahead of it by starting a replica.
		if s.resolvePlacement(req, canonical, decision, now, len(remaining) == 0) {
			remaining = append(remaining, req)
		} else {
			s.releasePlacementClaim(req)
			s.releaseContextTransition(req)
			queueChanged = true
		}
		if ownsTransition || (needsTransition && decision.Action != ActionReject) {
			transitionBarrier[canonical] = true
		}
	}
	s.queued = remaining
	if len(remaining) == 0 {
		s.placement.placementRetryAt = time.Time{}
	}
	broadcastQueuePositions(s.queued)
	s.ensurePlacementClaim(now)
	drained = s.reconcileReplicaDrains(now) || drained
	s.startPendingMoves(now)
	if drained {
		s.drainQueuePlacement()
	}
}

// onSwapDonePlacement fans a matching generation out to its waiters, then
// reconciles the resident and recomputes the queue. A stale generation is
// ignored so a late result cannot release a newer load's capacity.
//
// Only a confirmed StateReady serves waiters. Any other outcome (load error,
// unknown state, stopping, stopped, shutdown or otherwise not ready) resolves
// every waiter with a controlled error and releases its reservation exactly
// once; nothing is re-enqueued. The resident's vector stays accounted while the
// process is stopping or its state is unknown, because VRAM is not confirmed
// freed until the process reports stopped or shut down.
func (s *FIFO) onSwapDonePlacement(ev SwapDone) {
	sw, ok := s.active[ev.ModelID]
	if !ok || sw.generation != ev.Generation || sw.placement == nil {
		return
	}
	sw.cancel()
	delete(s.active, ev.ModelID)
	logical := s.logicalForKey(ev.ModelID)

	now := s.placement.cfg.Clock()
	state, stateOK := s.effects.ModelState(ev.ModelID)
	_, inventoryOK := s.placement.gpuSnapshot()
	processReady := stateOK && state == process.StateReady
	ready := ev.Err == nil && processReady && inventoryOK
	confirmedStopped := stateOK && (state == process.StateStopped || state == process.StateShutdown)
	if policy, moving := s.placement.moves[logical]; moving && placementDecisionMatchesMove(s.placement, policy, sw.placement) {
		delete(s.placement.moves, logical)
		if !ready {
			if resident := s.placement.residents[ev.ModelID]; resident != nil {
				resident.draining = false
				resident.drainFor = ""
			}
		}
	}

	if resident := s.placement.residents[ev.ModelID]; resident != nil {
		switch {
		case confirmedStopped:
			delete(s.placement.residents, ev.ModelID)
			if s.inFlight[ev.ModelID] == 0 {
				delete(s.placement.logicalByPhysical, ev.ModelID)
			}
		case processReady:
			resident.state = InstanceReady
			s.placement.host.onLoaded(ev.ModelID)
			slots := ev.Slots
			if slots == 0 {
				slots = resident.pendingSlots
			}
			resident.pendingSlots = 0
			if slots > 0 || resident.capacityObserved {
				resident.capacityPending = false
			}
			if slots > 0 {
				s.setVerifiedSlots(resident, slots)
			}
			resident.committed = false
			resident.generation = 0
			resident.lastActive = now
			resident.ttlRetry = time.Time{}
		default:
			resident.state = InstanceSaturated
			resident.committed = false
			resident.generation = 0
		}
	}

	// Separate live waiters from ones already gone or over deadline so the
	// fanout decision counts only callers it can actually serve.
	live := make([]HandlerReq, 0, len(sw.waiters))
	for _, waiter := range sw.waiters {
		if s.expiredPlacementWaiter(waiter, now) {
			continue
		}
		if reqCancelled(waiter) {
			s.logger.Debugf("%s: dropping cancelled waiter for %s at swap completion", s.name, ev.ModelID)
			s.forgetPlacementDeadline(waiter)
			s.release(logical)
			s.updateManualRequest(waiter, "cancelled", "", "client cancelled during model load")
			continue
		}
		live = append(live, waiter)
	}
	if ready && (placementHasInferenceWaiter(live) || sw.placement.ReplicaReason == ReasonReplicaProactive) {
		if resident := s.placement.residents[ev.ModelID]; resident != nil {
			if elapsed := now.Sub(resident.loadStarted); elapsed > 0 {
				s.observeReplicaLoad(logical, elapsed)
			}
		}
	}

	if !ready {
		if s.retryFailedPlacement(sw, logical, live, confirmedStopped, inventoryOK, ev.Err, now) {
			return
		}
		for _, waiter := range live {
			err := ev.Err
			if err == nil {
				if !inventoryOK {
					err = fmt.Errorf("%s: GPU inventory changed since placement was enabled", s.name)
				} else {
					err = fmt.Errorf("%s: model %s not ready after placement load (state %v)", s.name, ev.ModelID, state)
				}
			}
			s.logger.Debugf("%s: swap done %s did not become ready (state %v), failing waiter", s.name, ev.ModelID, state)
			s.refuseWaiter(waiter, logical, err)
		}
	} else if decision, fanout := s.fanoutReplicaPlanForWaiters(ev.ModelID, logical, live, now); fanout {
		// The queued excess must wait for a real slot, so the queue is not
		// drained in the same cycle that spreads the burst.
		s.startPlacementFanout(ev.ModelID, logical, live, decision, now)
		return
	} else {
		for _, waiter := range live {
			resident := s.placement.residents[ev.ModelID]
			if resident != nil && !s.requestCanUsePlacement(waiter, logical, ev.ModelID, resident.vector) {
				s.enqueue(waiter)
				continue
			}
			if s.inFlight[ev.ModelID] >= s.instanceCapacity(logical, ev.ModelID) {
				s.logger.Debugf("%s: queuing waiter for %s (instance at concurrency limit)", s.name, ev.ModelID)
				s.enqueue(waiter)
				continue
			}
			s.grantPhysical(waiter, ev.ModelID, logical)
		}
	}
	s.reconcileResidents(now)
	s.reconcileReplicaDrains(now)
	s.drainQueuePlacement()
}

// retryFailedPlacement requeues live waiters once after a failed individual
// GPU load, but only after the process is confirmed stopped and the inventory
// still matches. The retry keeps the original reservation/deadline and rules
// out both the failed GPU and split/replica fallbacks.
func (s *FIFO) retryFailedPlacement(sw *activeSwap, canonical string, waiters []HandlerReq, confirmedStopped, inventoryOK bool, loadErr error, now time.Time) bool {
	var decisionErr PlacementDecisionError
	if errors.As(loadErr, &decisionErr) && (decisionErr.Reason == ReasonGPUOffline || decisionErr.Reason == ReasonCircuitOpen) {
		return false
	}
	if sw == nil || sw.placement == nil || sw.placementRetries > 0 || !confirmedStopped || !inventoryOK || len(waiters) == 0 {
		return false
	}
	model, ok := s.placement.cfg.Models[canonical]
	if !ok || model.Request.Single <= 0 {
		return false
	}
	decision := sw.placement
	if decision.Action != ActionLoad || (decision.Reason != ReasonDirectSingle && decision.Reason != ReasonEvictSingle) ||
		len(decision.GPUs) != 1 || positiveVectorEntries(decision.Vector) != 1 {
		return false
	}
	failedGPU := ""
	for i, bytes := range decision.Vector {
		if bytes <= 0 {
			continue
		}
		if i >= len(s.placement.gpuOrder) {
			return false
		}
		failedGPU = s.placement.gpuOrder[i]
	}
	if failedGPU == "" || decision.GPUs[0] != failedGPU {
		return false
	}

	retryWaiters := make([]HandlerReq, len(waiters))
	for i, waiter := range waiters {
		waiter.placementRetries = sw.placementRetries + 1
		waiter.placementExcludedGPU = failedGPU
		waiter.ContextTokens = decision.Context
		retryWaiters[i] = waiter
	}
	s.logger.Debugf("%s: retrying failed single-GPU load for %s on an alternate GPU; excluding %s", s.name, canonical, failedGPU)
	s.queued = append(retryWaiters, s.queued...)
	broadcastQueuePositions(s.queued)
	s.reconcileResidents(now)
	s.drainQueuePlacement()
	return true
}

// onServeDonePlacement records last activity at request completion and retries
// the queue once the model is idle, mirroring the legacy counters.
func (s *FIFO) onServeDonePlacement(ev ServeDoneEvent) {
	logical := s.logicalForKey(ev.ModelID)
	s.inFlight[ev.ModelID]--
	s.release(logical)

	now := s.placement.cfg.Clock()
	s.freeSlot(ev.ModelID, ev.RequestID)
	if ev.Inference {
		if start, ok := s.placement.serviceStarts[ev.RequestID]; ok {
			elapsed := now.Sub(start.at)
			delete(s.placement.serviceStarts, ev.RequestID)
			if elapsed > 0 {
				s.observeReplicaService(logical, start.physical, elapsed)
			}
		}
	}
	if resident := s.placement.residents[ev.ModelID]; resident != nil {
		resident.lastActive = now
		resident.ttlRetry = time.Time{}
	}
	if record, ok := s.placement.manualRequests[ev.RequestID]; ok && ev.RequestID != "" {
		record.State = "completed"
		s.placement.manualRequests[ev.RequestID] = record
		s.pruneManualRequestHistory()
	}
	if s.inFlight[ev.ModelID] <= 0 {
		delete(s.inFlight, ev.ModelID)
		if _, resident := s.placement.residents[ev.ModelID]; !resident {
			delete(s.placement.logicalByPhysical, ev.ModelID)
		}
	}
	// A freed slot may still leave the instance below its limit with other
	// requests in flight, so the queue is retried on every completion.
	s.reconcileResidents(now)
	s.reclaimStartingWaiter(ev.ModelID, logical)
	s.drainQueuePlacement()
}

// reclaimStartingWaiter moves the oldest request still waiting for another
// copy of the model to finish loading onto a ready instance that just freed a
// slot, unless the queue holds an older request for the same model. Requests
// already sent to a backend are never moved.
func (s *FIFO) reclaimStartingWaiter(physical, logical string) {
	resident := s.placement.residents[physical]
	if resident == nil || resident.state != InstanceReady || resident.draining {
		return
	}
	if resident.signature != s.placement.cfg.Models[logical].Request.Signature {
		return
	}
	if s.inFlight[physical] >= s.instanceCapacity(logical, physical) {
		return
	}
	// Same rule as the normal grant path: an eviction victim takes no new work.
	if s.placementVictimizes(physical) {
		return
	}
	// The inventory is read live: a GPU can go offline before the scheduler
	// has handled the event that retires its instances.
	gpus, ok := s.placement.gpuSnapshot()
	if !ok {
		return
	}
	for i, bytes := range resident.vector {
		if bytes > 0 && (i >= len(gpus) || gpus[i].Offline) {
			return
		}
	}
	var swap *activeSwap
	index := -1
	for key, sw := range s.active {
		if key == physical || s.logicalForKey(key) != logical {
			continue
		}
		for i, w := range sw.waiters {
			if reqCancelled(w) || w.placementRetries > 0 || w.PlacementMode != "" || w.ContextTokens > 0 {
				continue
			}
			if index < 0 || (w.Sequence > 0 && w.Sequence < swap.waiters[index].Sequence) {
				swap, index = sw, i
			}
		}
	}
	if index < 0 {
		return
	}
	waiter := swap.waiters[index]
	for _, q := range s.queued {
		if s.logicalForKey(q.Model) == logical && q.Sequence > 0 && waiter.Sequence > 0 && q.Sequence < waiter.Sequence {
			return
		}
	}
	swap.waiters = append(swap.waiters[:index:index], swap.waiters[index+1:]...)
	s.logger.Debugf("%s: moving request for %s from a starting copy to ready %s", s.name, logical, physical)
	s.grantPhysical(waiter, physical, logical)
}

func placementHasInferenceWaiter(waiters []HandlerReq) bool {
	for _, waiter := range waiters {
		if waiter.Inference {
			return true
		}
	}
	return false
}

// onCancelPlacement prunes a disconnected caller from the queue and from every
// load's waiters, releasing its slot exactly once. The load itself keeps its
// committed resident until completion even if it was the last waiter.
func (s *FIFO) onCancelPlacement(req HandlerReq) {
	removed := false
	if len(s.queued) > 0 {
		kept := s.queued[:0]
		for _, queued := range s.queued {
			if queued.Respond == req.Respond {
				removed = true
				s.forgetPlacementDeadline(queued)
				s.release(s.placement.canonical(queued.Model))
				continue
			}
			kept = append(kept, queued)
		}
		s.queued = kept
	}

	for _, sw := range s.active {
		filtered := sw.waiters[:0]
		for _, waiter := range sw.waiters {
			if waiter.Respond == req.Respond {
				removed = true
				s.forgetPlacementDeadline(waiter)
				s.release(s.placement.canonical(waiter.Model))
				continue
			}
			filtered = append(filtered, waiter)
		}
		sw.waiters = filtered
	}

	if removed {
		s.updateManualRequest(req, "cancelled", "", "client cancelled before dispatch")
		s.logger.Debugf("%s: cancelled request for model %s pruned from placement scheduler", s.name, req.Model)
		broadcastQueuePositions(s.queued)
		s.reconcileReplicaDrains(s.placement.cfg.Clock())
		s.releaseContextTransition(req)
		s.releasePlacementClaim(req)
		s.drainQueuePlacement()
	}
}

// onUnloadPlacement cancels loads for the targets, stops the processes, then
// drops their residents so the next request replans rather than reusing a
// stopped instance.
func (s *FIFO) onUnloadPlacement(targets []string, timeout time.Duration) {
	unloadErr := fmt.Errorf("%s: model unloaded", s.name)
	targetsSet := make(map[string]bool, len(targets))
	for _, id := range targets {
		canonical := s.placement.canonical(id)
		if canonical == "" {
			canonical = id
		}
		targetsSet[canonical] = true
		// Unloading a logical model stops every copy; the replica key is only
		// added for models that opted into replication.
		if s.placement.cfg.Models[canonical].MaxReplicas >= 2 {
			targetsSet[ReplicaKey(canonical)] = true
		}
	}

	for id := range targetsSet {
		if id == s.placement.canonical(id) {
			delete(s.placement.moves, id)
			for _, resident := range s.placement.residents {
				if resident.drainFor == id {
					resident.draining, resident.drainFor, resident.drainRetry = false, "", time.Time{}
				}
			}
		}
		sw, ok := s.active[id]
		if !ok || sw.placement == nil {
			continue
		}
		logical := s.logicalForKey(id)
		sw.cancel()
		for _, waiter := range sw.waiters {
			s.refuseWaiter(waiter, logical, unloadErr)
		}
		delete(s.active, id)
	}

	if len(s.queued) > 0 {
		kept := s.queued[:0]
		for _, waiter := range s.queued {
			canonical := s.placement.canonical(waiter.Model)
			if targetsSet[canonical] {
				s.refuseWaiter(waiter, canonical, unloadErr)
				continue
			}
			kept = append(kept, waiter)
		}
		s.queued = kept
	}

	physicalTargets := make([]string, 0, len(targetsSet))
	for id := range targetsSet {
		physicalTargets = append(physicalTargets, id)
	}
	// Sort for deterministic effect processing
	sort.Strings(physicalTargets)
	s.effects.StopProcesses(timeout, physicalTargets)
	for id := range targetsSet {
		// The physical mapping survives: a caller already granted on this
		// process still reports OnServeDone after the unload.
		delete(s.placement.residents, id)
		if id == s.placement.canonical(id) {
			delete(s.placement.contextTransitions, id)
		}
	}
	now := s.placement.cfg.Clock()
	s.reconcileResidents(now)
	s.drainQueuePlacement()
}

// onShutdownPlacement releases every waiter and resident. Teardown itself is
// the baseRouter's responsibility.
func (s *FIFO) onShutdownPlacement(err error) {
	for _, sw := range s.active {
		logical := s.logicalForKey(sw.modelID)
		sw.cancel()
		for _, waiter := range sw.waiters {
			s.release(logical)
			s.updateManualRequest(waiter, "error", "", err.Error())
			s.effects.GrantError(waiter, err)
		}
	}
	for _, waiter := range s.queued {
		canonical := s.placement.canonical(waiter.Model)
		s.release(canonical)
		s.updateManualRequest(waiter, "error", "", err.Error())
		s.effects.GrantError(waiter, err)
	}
	s.active = make(map[string]*activeSwap)
	s.queued = nil
	s.placement.claim = nil
	s.placement.residents = make(map[string]*placementResident)
	s.placement.logicalByPhysical = make(map[string]string)
	s.placement.deadlines = make(map[chan HandlerResp]placementDeadline)
	s.placement.arrivals = make(map[chan HandlerResp]time.Time)
}

// evictionsPlacement is advisory and read-only: it plans each target with the
// same inputs an arriving request would use, but never queues, starts or stops
// anything, and never reconciles scheduler state.
func (s *FIFO) evictionsPlacement(targets []string) map[string]Eviction {
	out := make(map[string]Eviction, len(targets))
	now := s.placement.cfg.Clock()
	for _, target := range targets {
		canonical := s.placement.canonical(target)
		if canonical == "" {
			continue
		}
		state, ok := s.effects.ModelState(canonical)
		if !ok {
			continue
		}
		if sw, _ := s.placementLoadFor(canonical, ""); sw != nil && state != process.StateReady {
			state = process.StateStarting
		}
		decision, ok := s.placementPlan(canonical, now)
		if !ok {
			continue
		}
		var cost int64
		for _, victim := range decision.Victims {
			cost += s.costs[victim.LogicalID]
		}
		out[target] = Eviction{Models: victimIDs(decision), Cost: cost, State: state}
	}
	return out
}

func stoppedProcess(state process.ProcessState) bool {
	switch state {
	case process.StateStopped, process.StateShutdown:
		return true
	default:
		return false
	}
}
