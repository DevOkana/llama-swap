package scheduler

import (
	"math"
	"time"
)

// NoSlot means the backend chooses the slot itself.
const NoSlot = -1

// conversationSlot is what one backend slot was last given. A slot keeps the
// context of its last conversation, so returning there avoids reading it again.
type conversationSlot struct {
	conversation uint64
	family       uint64
	client       string
	tokens       int
	// borrowed marks a slot taken over from another conversation of the same
	// family, until the backend reports how much of it was reused.
	borrowed bool
	// worth ranks what would be lost by overwriting the slot: the tokens to
	// read again, plus the model's floor when it was last used. The floor
	// rises with each overwrite, so contexts nobody returns to lose out.
	worth     float64
	requestID string
}

// promptReads accumulates what backends reported for one model. Older samples
// fade, so the figures follow the hardware and the prompts in use.
type promptReads struct {
	ms, tokens     float64 // prompt tokens actually read and the time it took
	kept, expected float64 // tokens reused, out of those the slot should have held
}

const promptReadDecay = 0.75

// promptFamily is what conversations that start with the same tools and system
// prompt can reuse from each other.
type promptFamily struct {
	// shortest is the smallest conversation seen: the shared start is no
	// longer than that. It is the estimate until a reuse was observed.
	shortest int
	reused   int
	observed bool
}

func (f promptFamily) tokens() int {
	if f.observed {
		return f.reused
	}
	return f.shortest
}

// promptFamilyMemory bounds the families remembered per model. Forgetting them
// only costs learning them again.
const promptFamilyMemory = 1024

// PromptRead is a backend's report for one finished request.
type PromptRead struct {
	Instance     string
	Conversation uint64
	Read         int
	Cached       int
	ReadTime     time.Duration
}

// slotsOf returns the instance's slot memory, sized to what it can serve.
func (s *FIFO) slotsOf(resident *placementResident) []conversationSlot {
	size := resident.verifiedSlots
	if size <= 0 {
		size = s.instanceCapacity(resident.logicalID, resident.key)
	}
	if size < 1 {
		size = 1
	}
	if len(resident.slots) != size {
		slots := make([]conversationSlot, size)
		copy(slots, resident.slots)
		resident.slots = slots
	}
	return resident.slots
}

func (s *FIFO) conversationSlotOn(physical string, conversation uint64) (int, bool) {
	resident := s.placement.residents[physical]
	if resident == nil || conversation == 0 {
		return 0, false
	}
	for i, slot := range s.slotsOf(resident) {
		if slot.conversation == conversation {
			return i, true
		}
	}
	return 0, false
}

// keepConversation refines a reuse decision among the ready copies of a model:
// a known conversation returns to the copy that holds its context, and a new
// one goes where it overwrites nothing, unless sharing that copy would take
// longer than reading again on a less busy one. It never starts, stops or
// evicts.
func (s *FIFO) keepConversation(req HandlerReq, canonical string, snapshot Snapshot, request Request, decision Decision, now time.Time) Decision {
	if decision.Action != ActionReuse || req.Conversation == 0 {
		return decision
	}
	compatible := compatibleInstances(snapshot, request)
	if len(compatible) < 2 {
		return decision
	}
	for _, inst := range compatible {
		index, ok := s.conversationSlotOn(inst.Key, req.Conversation)
		if !ok || inst.State == InstanceLoading || inst.Committed || !instanceGPUsOnline(snapshot, inst) {
			continue
		}
		if inst.State == InstanceReady {
			decision.Instance = inst.Key
			slot := s.placement.residents[inst.Key].slots[index]
			home := inst.Key
			if slot.requestID != "" {
				home = ""
			}
			if quickest, ok := s.quickestCopy(req, canonical, snapshot, compatible, home, slot.tokens); ok {
				decision.Instance = quickest.Key
			}
			return decision
		}
		if inst.State == InstanceSaturated && s.worthWaiting(req, canonical, inst, index, now) {
			s.armPlacementRetry(now)
			return Decision{Action: ActionWait, Reason: ReasonConversationCopyBusy, Instance: inst.Key}
		}
		return decision
	}

	if inst, ok := s.quickestCopy(req, canonical, snapshot, compatible, "", 0); ok {
		decision.Instance = inst.Key
		return decision
	}

	cheapest := math.Inf(1)
	var best []Instance
	for _, inst := range compatible {
		resident := s.placement.residents[inst.Key]
		if resident == nil || inst.State != InstanceReady {
			continue
		}
		index := s.slotToOverwrite(resident, req.PromptFamily)
		if index == NoSlot {
			continue
		}
		worth := s.overwriteCost(canonical, resident.slots[index], req.PromptFamily)
		if worth < cheapest {
			cheapest, best = worth, nil
		}
		if worth == cheapest {
			best = append(best, inst)
		}
	}
	if inst, ok := bestServingReady(snapshot, best); ok {
		decision.Instance = inst.Key
	}
	return decision
}

// quickestCopy weighs the time lost by sharing a copy against the time to read
// contexts again: the conversation's own tokens outside home, the copy that
// holds them, and whatever it overwrites. ok is false until both were measured.
func (s *FIFO) quickestCopy(req HandlerReq, canonical string, snapshot Snapshot, compatible []Instance, home string, tokens int) (Instance, bool) {
	var service time.Duration
	for _, inst := range compatible {
		service = max(service, inst.ServiceTime)
	}
	if service <= 0 || s.placement.reads[canonical].tokens <= 0 {
		return Instance{}, false
	}
	var best []Instance
	quickest, cheapest := time.Duration(math.MaxInt64), math.Inf(1)
	for _, inst := range compatible {
		resident := s.placement.residents[inst.Key]
		if resident == nil || inst.State != InstanceReady {
			continue
		}
		lost, cost := 0.0, math.Inf(-1)
		if inst.Key != home {
			index := s.slotToOverwrite(resident, req.PromptFamily)
			if index == NoSlot {
				continue
			}
			cost = s.overwriteCost(canonical, resident.slots[index], req.PromptFamily)
			lost = float64(tokens) + max(0, cost-s.placement.slotFloor[canonical])
		}
		took := time.Duration(inst.Active)*service + s.readingTime(canonical, lost)
		if took > quickest || took == quickest && cost > cheapest {
			continue
		}
		if took < quickest || cost < cheapest {
			quickest, cheapest, best = took, cost, nil
		}
		best = append(best, inst)
	}
	return bestServingReady(snapshot, best)
}

// readingTime is how long the backend takes to read that much lost context,
// from its own figures. It is zero until something was measured.
func (s *FIFO) readingTime(canonical string, tokens float64) time.Duration {
	reads := s.placement.reads[canonical]
	if reads.tokens <= 0 {
		return 0
	}
	if reads.expected > 0 {
		tokens *= reads.kept / reads.expected
	}
	return time.Duration(tokens * reads.ms / reads.tokens * float64(time.Millisecond))
}

// overwriteCost is what a conversation of this family loses by taking a slot:
// the context there, less the start it can keep using.
func (s *FIFO) overwriteCost(canonical string, slot conversationSlot, family uint64) float64 {
	if family == 0 || slot.family != family {
		return slot.worth
	}
	return slot.worth - float64(s.placement.families[canonical][family].tokens())
}

// slotToOverwrite is the idle slot that costs least to take. Unused slots are
// worth nothing.
func (s *FIFO) slotToOverwrite(resident *placementResident, family uint64) int {
	best, cheapest := NoSlot, math.Inf(1)
	for i, slot := range s.slotsOf(resident) {
		if cost := s.overwriteCost(resident.logicalID, slot, family); slot.requestID == "" && cost < cheapest {
			best, cheapest = i, cost
		}
	}
	return best
}

// learnFamily records the size of a conversation and, if it took over a slot of
// its family, how much of it the backend could keep.
func (s *FIFO) learnFamily(canonical string, slot conversationSlot, read PromptRead) {
	if slot.family == 0 {
		return
	}
	families := s.placement.families[canonical]
	if families == nil || len(families) >= promptFamilyMemory {
		families = make(map[uint64]promptFamily)
		s.placement.families[canonical] = families
	}
	family := families[slot.family]
	if size := read.Read + read.Cached; family.shortest == 0 || size < family.shortest {
		family.shortest = size
	}
	if slot.borrowed {
		family.reused, family.observed = read.Cached, true
	}
	families[slot.family] = family
}

// worthWaiting compares the wait for a busy copy with reading the conversation
// again elsewhere, using only observed times. Time already waited counts, so a
// request never waits longer than the reading would have taken.
func (s *FIFO) worthWaiting(req HandlerReq, canonical string, inst Instance, index int, now time.Time) bool {
	if inst.ServiceTime <= 0 {
		return false
	}
	reading := s.readingTime(canonical, float64(s.placement.residents[inst.Key].slots[index].tokens))

	remaining := inst.ServiceTime
	for _, start := range s.placement.serviceStarts {
		if start.physical == inst.Key {
			remaining = min(remaining, max(0, inst.ServiceTime-now.Sub(start.at)))
		}
	}
	return s.placementWaitAge(req, now)+remaining < reading
}

// takeSlot records which slot a request is about to use: its conversation's
// own, else the one that costs least to overwrite.
func (s *FIFO) takeSlot(req HandlerReq, physical, canonical string) (int, *ContextMove) {
	resident := s.placement.residents[physical]
	if resident == nil || !req.Inference || req.RequestID == "" {
		return NoSlot, nil
	}
	slots := s.slotsOf(resident)
	best := s.slotToOverwrite(resident, req.PromptFamily)
	if best == NoSlot {
		return NoSlot, nil
	}
	if own, ok := s.conversationSlotOn(physical, req.Conversation); ok && slots[own].requestID == "" {
		best = own
	} else {
		s.placement.slotFloor[canonical] = max(s.placement.slotFloor[canonical], slots[best].worth)
	}
	if req.Conversation != 0 {
		// The conversation moves on from here: its older context elsewhere is
		// the first that should be overwritten.
		for _, other := range s.placement.residents {
			if other.logicalID != canonical || other == resident {
				continue
			}
			for i := range other.slots {
				if other.slots[i].conversation == req.Conversation && other.slots[i].requestID == "" {
					other.slots[i] = conversationSlot{}
				}
			}
		}
	}
	previous := slots[best]
	slot := conversationSlot{conversation: req.Conversation, family: req.PromptFamily, client: req.Client, requestID: req.RequestID}
	if slots[best].conversation == req.Conversation {
		slot.tokens = slots[best].tokens
	} else {
		slot.borrowed = req.PromptFamily != 0 && slots[best].family == req.PromptFamily
	}
	slot.worth = s.slotWorth(canonical, slot.tokens)
	slots[best] = slot
	if !s.placement.cfg.Models[canonical].LlamaServer || resident.verifiedSlots <= 0 {
		return NoSlot, nil
	}
	return best, s.planContextMove(canonical, req.Conversation, best, previous)
}

// slotWorth is always positive, so any used slot outranks an unused one.
func (s *FIFO) slotWorth(canonical string, tokens int) float64 {
	return s.placement.slotFloor[canonical] + float64(tokens) + 1
}

func (s *FIFO) freeSlot(physical, requestID string) {
	resident := s.placement.residents[physical]
	if resident == nil || requestID == "" {
		return
	}
	for i := range resident.slots {
		if resident.slots[i].requestID == requestID {
			resident.slots[i].requestID = ""
		}
	}
}

// OnPromptRead learns the reading speed, how much context is really reused,
// and the size of the conversation, all from the backend's own figures.
func (s *FIFO) OnPromptRead(read PromptRead) {
	if s.placement == nil || read.Read < 0 || read.Cached < 0 || read.ReadTime < 0 {
		return
	}
	resident := s.placement.residents[read.Instance]
	if resident == nil {
		return
	}
	reads := s.placement.reads[resident.logicalID]
	if read.Read > 0 && read.ReadTime > 0 {
		reads.ms = reads.ms*promptReadDecay + float64(read.ReadTime)/float64(time.Millisecond)
		reads.tokens = reads.tokens*promptReadDecay + float64(read.Read)
	}
	if index, ok := s.conversationSlotOn(read.Instance, read.Conversation); ok {
		slot := &resident.slots[index]
		if slot.tokens > 0 {
			reads.kept = reads.kept*promptReadDecay + float64(min(read.Cached, slot.tokens))
			reads.expected = reads.expected*promptReadDecay + float64(slot.tokens)
		}
		s.learnFamily(resident.logicalID, *slot, read)
		slot.borrowed = false
		slot.tokens = read.Read + read.Cached
		slot.worth = s.slotWorth(resident.logicalID, slot.tokens)
	}
	s.placement.reads[resident.logicalID] = reads
}
