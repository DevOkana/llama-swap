package scheduler

import (
	"math"
	"time"
)

// SavedContext is a conversation's context kept outside the backend's slots.
type SavedContext struct {
	Model        string
	Conversation uint64
	Tokens       int
	Client       string
}

// ContextMove tells whoever serves a request what to do with the slot first:
// save the context about to be overwritten, then restore the request's own.
// Either half may be nil.
type ContextMove struct {
	Slot    int
	Save    *SavedContext
	Restore *SavedContext
}

// ContextMoved reports how one half of a ContextMove went.
type ContextMoved struct {
	Context SavedContext
	Restore bool
	Took    time.Duration
	// Dropped lists contexts that are no longer available, including this one
	// when it failed.
	Dropped []uint64
	Err     error
}

// contextStore is what the scheduler knows about saved contexts of one model.
type contextStore struct {
	saved map[uint64]int // tokens by conversation
	// returned holds conversations seen more than once. Only those are saved:
	// writing gigabytes for a question nobody continues wears the disk out.
	returned map[uint64]bool
	seen     map[uint64]bool

	saveMs, saveTokens       float64
	restoreMs, restoreTokens float64

	restores int
	gainedMs float64 // reading avoided by restores, less the time they took
}

// contextStoreMemory bounds the conversations remembered per model. Forgetting
// one only costs reading it again.
const contextStoreMemory = 4096

func (c *contextStore) note(conversation uint64) {
	if c.seen[conversation] {
		c.returned[conversation] = true
		return
	}
	if len(c.seen) >= contextStoreMemory {
		clear(c.seen)
		clear(c.returned)
	}
	c.seen[conversation] = true
}

func perToken(ms, tokens float64) float64 {
	if tokens <= 0 {
		return 0
	}
	return ms / tokens
}

func (s *FIFO) contextStoreFor(canonical string) *contextStore {
	if !s.placement.cfg.Models[canonical].SavesContexts {
		return nil
	}
	store := s.placement.contexts[canonical]
	if store == nil {
		store = &contextStore{saved: map[uint64]int{}, returned: map[uint64]bool{}, seen: map[uint64]bool{}}
		s.placement.contexts[canonical] = store
	}
	return store
}

// planContextMove decides whether moving contexts costs less than reading them
// again, from measured times only. Until a save was timed there is nothing to
// compare with, so the first one is the measurement.
func (s *FIFO) planContextMove(canonical string, conversation uint64, slot int, previous conversationSlot) *ContextMove {
	store := s.contextStoreFor(canonical)
	if store == nil || slot == NoSlot {
		return nil
	}
	if conversation != 0 {
		store.note(conversation)
	}
	if previous.conversation == conversation && conversation != 0 {
		return nil
	}
	reads := s.placement.reads[canonical]
	reading := perToken(reads.ms, reads.tokens)
	saving, restoring := perToken(store.saveMs, store.saveTokens), perToken(store.restoreMs, store.restoreTokens)

	move := &ContextMove{Slot: slot}
	if tokens := previous.tokens; tokens > 0 && reading > 0 && store.returned[previous.conversation] {
		// What an older copy already covers does not need saving again.
		gain := float64(tokens-min(tokens, store.saved[previous.conversation])) * reading
		if gain > float64(tokens)*(saving+restoring) {
			move.Save = &SavedContext{Model: canonical, Conversation: previous.conversation, Tokens: tokens, Client: previous.client}
		}
	}
	if tokens := store.saved[conversation]; conversation != 0 && tokens > 0 && restoring < reading {
		move.Restore = &SavedContext{Model: canonical, Conversation: conversation, Tokens: tokens}
	}
	if move.Save == nil && move.Restore == nil {
		return nil
	}
	return move
}

// OnContextMoved records what is available and how long moving it took.
func (s *FIFO) OnContextMoved(moved ContextMoved) {
	if s.placement == nil {
		return
	}
	store := s.contextStoreFor(moved.Context.Model)
	if store == nil {
		return
	}
	ms, tokens := float64(moved.Took)/float64(time.Millisecond), float64(moved.Context.Tokens)
	if moved.Err == nil && tokens > 0 && !math.IsInf(ms, 0) {
		if moved.Restore {
			store.restoreMs = store.restoreMs*promptReadDecay + ms
			store.restoreTokens = store.restoreTokens*promptReadDecay + tokens
			store.restores++
			reads := s.placement.reads[moved.Context.Model]
			store.gainedMs += tokens*perToken(reads.ms, reads.tokens) - ms
		} else {
			store.saveMs = store.saveMs*promptReadDecay + ms
			store.saveTokens = store.saveTokens*promptReadDecay + tokens
			store.saved[moved.Context.Conversation] = moved.Context.Tokens
		}
	}
	for _, conversation := range moved.Dropped {
		delete(store.saved, conversation)
	}
}
