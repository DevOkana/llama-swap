package router

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

// ErrSavedContextNotFound means no file holds the conversation.
var ErrSavedContextNotFound = errors.New("saved context not found")

// SavedContextFile describes one conversation on disk, never its contents.
type SavedContextFile struct {
	Conversation string    `json:"conversation"`
	Client       string    `json:"client,omitempty"`
	Tokens       int       `json:"tokens"`
	Bytes        int64     `json:"bytes"`
	SavedAt      time.Time `json:"savedAt"`
}

// SavedContextsStatus is where a model's conversations are.
type SavedContextsStatus struct {
	Model      string                  `json:"model"`
	LimitBytes int64                   `json:"limitBytes"`
	UsedBytes  int64                   `json:"usedBytes"`
	Restores   int                     `json:"restores"`
	GainedMs   float64                 `json:"gainedMs"`
	Slots      []scheduler.ContextSlot `json:"slots"`
	Saved      []SavedContextFile      `json:"saved"`
}

// SavedContextsRouter shows and deletes the contexts a model saved to disk.
type SavedContextsRouter interface {
	SavedContexts(ctx context.Context, model string) (SavedContextsStatus, error)
	DeleteSavedContext(ctx context.Context, model, conversation string) error
	DeleteSavedContexts(ctx context.Context, model string) error
}

func (c *contextFiles) list() ([]contextFile, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.files), c.used
}

// remove deletes the listed files that match and returns their conversations. A
// context being written is not listed yet, so it is left alone. A file that
// cannot be deleted stays listed and counted.
func (c *contextFiles) remove(match func(contextFile) bool) (deleted []uint64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range slices.Clone(c.files) {
		if !match(f) {
			continue
		}
		if e := os.Remove(filepath.Join(c.dir, c.name(f.conversation))); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("deleting saved context: %w", e))
			continue
		}
		c.forget(f.conversation)
		deleted = append(deleted, f.conversation)
	}
	return deleted, err
}

// SavedContexts returns the slots in use and the files on disk, latest first.
func (b *baseRouter) SavedContexts(ctx context.Context, model string) (SavedContextsStatus, error) {
	var status scheduler.ContextsStatus
	err := b.controlContexts(ctx, func(fifo *scheduler.FIFO) (err error) {
		status, err = fifo.ContextsStatus(model)
		return err
	})
	if err != nil {
		return SavedContextsStatus{}, err
	}
	files := b.contexts[model]
	if files == nil {
		return SavedContextsStatus{}, scheduler.ErrContextsNotSaved
	}
	saved, used := files.list()
	out := SavedContextsStatus{
		Model: model, LimitBytes: files.limit, UsedBytes: used, Restores: status.Restores,
		GainedMs: status.GainedMs, Slots: status.Slots, Saved: make([]SavedContextFile, 0, len(saved)),
	}
	for _, f := range slices.Backward(saved) {
		out.Saved = append(out.Saved, SavedContextFile{
			Conversation: scheduler.ConversationID(f.conversation), Client: f.client, Tokens: f.tokens, Bytes: f.bytes, SavedAt: f.savedAt,
		})
	}
	return out, nil
}

// DeleteSavedContext deletes one file. The conversation is read again when it
// returns, unless a slot still holds it.
func (b *baseRouter) DeleteSavedContext(ctx context.Context, model, conversation string) error {
	return b.deleteContexts(ctx, model, func(f contextFile) bool { return scheduler.ConversationID(f.conversation) == conversation }, true)
}

// DeleteSavedContexts deletes every file of a model.
func (b *baseRouter) DeleteSavedContexts(ctx context.Context, model string) error {
	return b.deleteContexts(ctx, model, func(contextFile) bool { return true }, false)
}

func (b *baseRouter) deleteContexts(ctx context.Context, model string, match func(contextFile) bool, required bool) error {
	files := b.contexts[model]
	if files == nil {
		if err := b.controlContexts(ctx, func(fifo *scheduler.FIFO) error { return fifo.ForgetContexts(model, nil) }); err != nil {
			return err
		}
		return scheduler.ErrContextsNotSaved
	}
	deleted, err := files.remove(match)
	// A restore planned before the scheduler hears of it fails and is read
	// normally, which also makes the scheduler forget the file.
	if forgetErr := b.controlContexts(ctx, func(fifo *scheduler.FIFO) error { return fifo.ForgetContexts(model, deleted) }); err == nil {
		err = forgetErr
	}
	if err == nil && required && len(deleted) == 0 {
		return ErrSavedContextNotFound
	}
	return err
}

func (b *baseRouter) controlContexts(ctx context.Context, fn func(*scheduler.FIFO) error) error {
	fifo, ok := b.schedule.(*scheduler.FIFO)
	if !ok {
		return scheduler.ErrManualPlacementDisabled
	}
	var resultErr error
	if err := b.runControl(ctx, func() { resultErr = fn(fifo) }); err != nil {
		return err
	}
	return resultErr
}
