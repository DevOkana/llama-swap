package scheduler

import "time"

// NoSlot means the backend chooses the slot itself.
const NoSlot = -1

// conversationSlot is what one backend slot was last given. A slot keeps the
// context of its last conversation, so returning there avoids reading it again.
type conversationSlot struct {
	conversation uint64
	tokens       int
	lastUsed     time.Time
	requestID    string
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

	var roomy []Instance
	for _, inst := range compatible {
		if resident := s.placement.residents[inst.Key]; resident != nil && s.hasUnusedSlot(resident) {
			roomy = append(roomy, inst)
		}
	}
	if inst, ok := bestServingReady(snapshot, roomy); ok {
		decision.Instance = inst.Key
	}
	return decision
}

func (s *FIFO) hasUnusedSlot(resident *placementResident) bool {
	for _, slot := range s.slotsOf(resident) {
		if slot.conversation == 0 && slot.requestID == "" {
			return true
		}
	}
	return false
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
// own, else an unused one, else the idle one used longest ago.
func (s *FIFO) takeSlot(req HandlerReq, physical, canonical string, now time.Time) int {
	resident := s.placement.residents[physical]
	if resident == nil || !req.Inference || req.RequestID == "" {
		return NoSlot
	}
	slots := s.slotsOf(resident)
	best := NoSlot
	for i, slot := range slots {
		if slot.requestID != "" {
			continue
		}
		if req.Conversation != 0 && slot.conversation == req.Conversation {
			best = i
			break
		}
		if best == NoSlot || slot.lastUsed.Before(slots[best].lastUsed) {
			best = i
		}
	}
	if best == NoSlot {
		return NoSlot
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
	slot := conversationSlot{conversation: req.Conversation, lastUsed: now, requestID: req.RequestID}
	if slots[best].conversation == req.Conversation {
		slot.tokens = slots[best].tokens
	}
	slots[best] = slot
	if !s.placement.cfg.Models[canonical].LlamaServer || resident.verifiedSlots <= 0 {
		return NoSlot
	}
	return best
}

func (s *FIFO) freeSlot(physical, requestID string, now time.Time) {
	resident := s.placement.residents[physical]
	if resident == nil || requestID == "" {
		return
	}
	for i := range resident.slots {
		if resident.slots[i].requestID == requestID {
			resident.slots[i].requestID = ""
			resident.slots[i].lastUsed = now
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
	}
	s.placement.reads[resident.logicalID] = reads
}
