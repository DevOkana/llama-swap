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
	tokens       int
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
// one goes where it overwrites nothing. It never starts, stops or evicts.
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
			return decision
		}
		if inst.State == InstanceSaturated && s.worthWaiting(req, canonical, inst, index, now) {
			s.armPlacementRetry(now)
			return Decision{Action: ActionWait, Reason: ReasonConversationCopyBusy, Instance: inst.Key}
		}
		return decision
	}

	cheapest := math.Inf(1)
	var best []Instance
	for _, inst := range compatible {
		resident := s.placement.residents[inst.Key]
		if resident == nil || inst.State != InstanceReady {
			continue
		}
		index := s.slotToOverwrite(resident)
		if index == NoSlot {
			continue
		}
		worth := resident.slots[index].worth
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

// slotToOverwrite is the idle slot whose context costs least to lose. Unused
// slots are worth nothing.
func (s *FIFO) slotToOverwrite(resident *placementResident) int {
	best := NoSlot
	for i, slot := range s.slotsOf(resident) {
		if slot.requestID == "" && (best == NoSlot || slot.worth < resident.slots[best].worth) {
			best = i
		}
	}
	return best
}

// worthWaiting compares the wait for a busy copy with reading the conversation
// again elsewhere, using only observed times. Time already waited counts, so a
// request never waits longer than the reading would have taken.
func (s *FIFO) worthWaiting(req HandlerReq, canonical string, inst Instance, index int, now time.Time) bool {
	reads := s.placement.reads[canonical]
	if reads.tokens <= 0 || inst.ServiceTime <= 0 {
		return false
	}
	tokens := float64(s.placement.residents[inst.Key].slots[index].tokens)
	if reads.expected > 0 {
		tokens *= reads.kept / reads.expected
	}
	reading := time.Duration(tokens * reads.ms / reads.tokens * float64(time.Millisecond))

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
	best := s.slotToOverwrite(resident)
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
	slot := conversationSlot{conversation: req.Conversation, requestID: req.RequestID}
	if slots[best].conversation == req.Conversation {
		slot.tokens = slots[best].tokens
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
		slot.tokens = read.Read + read.Cached
		slot.worth = s.slotWorth(resident.logicalID, slot.tokens)
	}
	s.placement.reads[resident.logicalID] = reads
}
