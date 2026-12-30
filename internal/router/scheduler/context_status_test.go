package scheduler

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContextStatus_ReportsSlotsAndGains(t *testing.T) {
	r, say := contextStoreRig(t, true)
	say(1)
	say(2)
	say(1)
	move := say(2)
	r.s.OnContextMoved(ContextMoved{Context: *move.Save, Took: 8 * time.Second})
	move = say(1)
	require.NotNil(t, move.Restore)
	r.s.OnContextMoved(ContextMoved{Context: *move.Restore, Restore: true, Took: 4 * time.Second})

	status, err := r.s.ContextsStatus("m")
	require.NoError(t, err)
	assert.Equal(t, 1, status.Restores)
	assert.InDelta(t, 96000, status.GainedMs, 1, "100 s of reading, less the 4 s it took")
	assert.Contains(t, status.Slots, ContextSlot{Instance: "m", Conversation: ConversationID(1), Tokens: 50000})
}

func TestContextStatus_FailedRestoreGainsNothing(t *testing.T) {
	r, _ := contextStoreRig(t, true)
	r.s.OnContextMoved(ContextMoved{Context: SavedContext{Model: "m", Conversation: 1, Tokens: 10}, Restore: true, Err: assert.AnError})
	status, err := r.s.ContextsStatus("m")
	require.NoError(t, err)
	assert.Zero(t, status.Restores)
	assert.Zero(t, status.GainedMs)
}

func TestContextStatus_ForgottenContextIsNotRestored(t *testing.T) {
	r, say := contextStoreRig(t, true)
	say(1)
	say(2)
	say(1)
	move := say(2)
	r.s.OnContextMoved(ContextMoved{Context: *move.Save, Took: 8 * time.Second})
	require.NoError(t, r.s.ForgetContexts("m", []uint64{1}))
	move = say(1)
	assert.True(t, move == nil || move.Restore == nil)
}

func TestContextStatus_OnlyForModelsThatSave(t *testing.T) {
	r, _ := contextStoreRig(t, false)
	_, err := r.s.ContextsStatus("m")
	assert.ErrorIs(t, err, ErrContextsNotSaved)
	_, err = r.s.ContextsStatus("unknown")
	assert.ErrorIs(t, err, ErrModelNotFound)
	assert.ErrorIs(t, r.s.ForgetContexts("m", nil), ErrContextsNotSaved)
}
