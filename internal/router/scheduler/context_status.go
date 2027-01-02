package scheduler

import (
	"errors"
	"fmt"
	"sort"
)

// ErrContextsNotSaved means the model does not save contexts to disk.
var ErrContextsNotSaved = errors.New("model does not save contexts")

// ContextSlot is what one slot of a loaded copy holds. Conversation is empty
// when the slot is unused or its last request carried no conversation.
type ContextSlot struct {
	Instance     string `json:"instance"`
	Slot         int    `json:"slot"`
	Conversation string `json:"conversation,omitempty"`
	Client       string `json:"client,omitempty"`
	Tokens       int    `json:"tokens"`
	Busy         bool   `json:"busy"`
}

// ContextsStatus is what the scheduler knows about a model's contexts.
type ContextsStatus struct {
	Slots    []ContextSlot
	Restores int
	GainedMs float64
}

// ConversationID is how a conversation is named outside the process. A number
// this large does not survive JavaScript.
func ConversationID(conversation uint64) string {
	return fmt.Sprintf("%016x", conversation)
}

func (s *FIFO) savedContextsModel(model string) error {
	if s.placement == nil {
		return ErrManualPlacementDisabled
	}
	cfg, ok := s.placement.cfg.Models[model]
	if !ok {
		return ErrModelNotFound
	}
	if !cfg.SavesContexts {
		return ErrContextsNotSaved
	}
	return nil
}

// ContextsStatus lists the slots of every loaded copy of a model.
func (s *FIFO) ContextsStatus(model string) (ContextsStatus, error) {
	if err := s.savedContextsModel(model); err != nil {
		return ContextsStatus{}, err
	}
	out := ContextsStatus{Slots: []ContextSlot{}}
	for key, resident := range s.placement.residents {
		if resident.logicalID != model || resident.verifiedSlots <= 0 {
			continue
		}
		for i, slot := range s.slotsOf(resident) {
			status := ContextSlot{Instance: key, Slot: i, Client: slot.client, Tokens: slot.tokens, Busy: slot.requestID != ""}
			if slot.conversation != 0 {
				status.Conversation = ConversationID(slot.conversation)
			}
			out.Slots = append(out.Slots, status)
		}
	}
	sort.Slice(out.Slots, func(i, j int) bool {
		a, b := out.Slots[i], out.Slots[j]
		return a.Instance < b.Instance || a.Instance == b.Instance && a.Slot < b.Slot
	})
	if store := s.placement.contexts[model]; store != nil {
		out.Restores, out.GainedMs = store.restores, store.gainedMs
	}
	return out, nil
}

// ForgetContexts stops planning restores of contexts that are being deleted.
func (s *FIFO) ForgetContexts(model string, conversations []uint64) error {
	if err := s.savedContextsModel(model); err != nil {
		return err
	}
	if store := s.placement.contexts[model]; store != nil {
		for _, conversation := range conversations {
			delete(store.saved, conversation)
		}
	}
	return nil
}
