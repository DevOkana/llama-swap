package scheduler

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every request goes to one copy with one slot, so two conversations always overwrite each other.
func contextStoreRig(t *testing.T, saves bool) (*conversationRig, func(c uint64) *ContextMove) {
	r := newConversationRig(t)
	model := r.s.placement.cfg.Models["m"]
	model.SavesContexts = saves
	r.s.placement.cfg.Models["m"] = model
	r.s.setVerifiedSlots(r.s.placement.residents["m"], 1)
	r.s.placement.residents["m"].slots = nil
	return r, func(c uint64) *ContextMove {
		id := fmt.Sprintf("turn-%d", len(r.f.grants))
		r.s.OnRequest(HandlerReq{
			Model: "m", Ctx: replicaContext(id), RequestID: id, Inference: true, Conversation: c, Slot: NoSlot,
			PlacementMode: "instance", GPUUUIDs: []string{"m"},
			Admit: make(chan error, 1), Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1),
		})
		grant := r.served(id)
		require.Equal(t, 0, grant.req.Slot)
		r.s.OnPromptRead(PromptRead{Instance: "m", Conversation: c, Read: 50000, ReadTime: 100 * time.Second})
		*r.now = r.now.Add(time.Second)
		r.finish(grant)
		return grant.req.Move
	}
}

func TestContextStore_SavesOnlyConversationsThatReturn(t *testing.T) {
	_, say := contextStoreRig(t, true)
	assert.Nil(t, say(1))
	assert.Nil(t, say(2), "conversation 1 was seen once: not worth writing")
	assert.Nil(t, say(1), "conversation 2 was seen once, and 1 was never saved")

	move := say(2)
	require.NotNil(t, move)
	assert.Equal(t, &SavedContext{Model: "m", Conversation: 1, Tokens: 50000}, move.Save)
	assert.Nil(t, move.Restore)
}

func TestContextStore_RestoresWhatWasSaved(t *testing.T) {
	r, say := contextStoreRig(t, true)
	say(1)
	say(2)
	say(1)
	move := say(2)
	r.s.OnContextMoved(ContextMoved{Context: *move.Save, Took: 8 * time.Second})

	move = say(1)
	require.NotNil(t, move)
	assert.Equal(t, &SavedContext{Model: "m", Conversation: 1, Tokens: 50000}, move.Restore)

	r.s.OnContextMoved(ContextMoved{Context: *move.Restore, Restore: true, Dropped: []uint64{1}, Err: assert.AnError})
	say(2)
	move = say(1)
	assert.True(t, move == nil || move.Restore == nil, "a context that failed to load is gone")
}

func TestContextStore_DoesNothingWhenReadingIsFaster(t *testing.T) {
	r, say := contextStoreRig(t, true)
	say(1)
	say(2)
	say(1)
	move := say(2)
	r.s.OnContextMoved(ContextMoved{Context: *move.Save, Took: 10 * time.Minute})
	say(1)
	move = say(2)
	assert.True(t, move == nil || move.Save == nil, "the disk is slower than reading again")
}

func TestContextStore_OffByDefault(t *testing.T) {
	_, say := contextStoreRig(t, false)
	for range 4 {
		assert.Nil(t, say(1))
		assert.Nil(t, say(2))
	}
}
