package router

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

func savedContextsFixture(t *testing.T) (*Capacity, string) {
	t.Helper()
	conf := placementConf(newFakeLlamaServer(t), newPlacementUpstream(t), config.ModelConfig{Placement: &config.ModelPlacement{SingleMiB: 8000, SavedContextsMiB: 1}})
	conf.Store = &config.Store{Path: filepath.Join(t.TempDir(), "swap.db")}
	off := conf.Models["m"]
	off.Placement = &config.ModelPlacement{SingleMiB: 8000}
	conf.Models["off"] = off
	return newPlacementCapacity(t, conf), conf.Store.ContextsPath()
}

func TestSavedContexts_ListAndDelete(t *testing.T) {
	r, dir := savedContextsFixture(t)
	files := r.contexts["m"]
	for c := uint64(1); c <= 3; c++ {
		require.NoError(t, os.WriteFile(filepath.Join(dir, files.name(c)), make([]byte, 10), 0o600))
		files.saved(scheduler.SavedContext{Model: "m", Conversation: c, Tokens: int(c) * 100, Client: "agent"}, 10)
	}

	status, err := r.SavedContexts(t.Context(), "m")
	require.NoError(t, err)
	require.Len(t, status.Saved, 3)
	assert.Equal(t, int64(30), status.UsedBytes)
	assert.Equal(t, int64(1<<20), status.LimitBytes)
	assert.NotNil(t, status.Slots)
	latest := status.Saved[0]
	assert.Equal(t, scheduler.ConversationID(3), latest.Conversation)
	assert.Equal(t, 300, latest.Tokens)
	assert.Equal(t, "agent", latest.Client)
	assert.False(t, latest.SavedAt.IsZero())

	require.NoError(t, r.DeleteSavedContext(t.Context(), "m", latest.Conversation))
	assert.NoFileExists(t, filepath.Join(dir, files.name(3)))
	assert.FileExists(t, filepath.Join(dir, files.name(2)))
	assert.ErrorIs(t, r.DeleteSavedContext(t.Context(), "m", latest.Conversation), ErrSavedContextNotFound)
	assert.ErrorIs(t, r.DeleteSavedContext(t.Context(), "m", "../swap.db"), ErrSavedContextNotFound)

	require.NoError(t, r.DeleteSavedContexts(t.Context(), "m"))
	assert.Zero(t, fileCount(t, dir))
	require.NoError(t, r.DeleteSavedContexts(t.Context(), "m"), "nothing left is not an error")
}

func TestSavedContexts_OnlyForModelsThatSave(t *testing.T) {
	r, _ := savedContextsFixture(t)
	_, err := r.SavedContexts(t.Context(), "off")
	assert.ErrorIs(t, err, scheduler.ErrContextsNotSaved)
	assert.ErrorIs(t, r.DeleteSavedContexts(t.Context(), "off"), scheduler.ErrContextsNotSaved)
	_, err = r.SavedContexts(t.Context(), "unknown")
	assert.ErrorIs(t, err, scheduler.ErrModelNotFound)

	status, err := r.PlacementStatus(t.Context())
	require.NoError(t, err)
	saves, ram := map[string]bool{}, map[string]*bool{}
	for _, model := range status.Models {
		saves[model.Model] = model.SavesContexts
		ram[model.Model] = model.ContextsInRAM
	}
	assert.Equal(t, map[string]bool{"m": true, "off": false}, saves)
	require.NotNil(t, ram["m"], "a llama-server model has the setting")
	assert.False(t, *ram["m"])
}

func TestSavedContexts_DeleteDuringSave(t *testing.T) {
	r, dir := savedContextsFixture(t)
	files := r.contexts["m"]
	kept := scheduler.SavedContext{Model: "m", Conversation: 1, Tokens: 100}
	path := filepath.Join(dir, files.name(1))
	require.NoError(t, os.WriteFile(path, make([]byte, 10), 0o600))
	files.saved(kept, 10)

	_, err := files.makeRoom(1, 100)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, make([]byte, 20), 0o600))
	require.NoError(t, r.DeleteSavedContexts(t.Context(), "m"))
	files.saved(kept, 20)

	assert.FileExists(t, path, "the listed file must exist")
	status, err := r.SavedContexts(t.Context(), "m")
	require.NoError(t, err)
	assert.Equal(t, int64(20), status.UsedBytes)
	require.NoError(t, r.DeleteSavedContexts(t.Context(), "m"))
	assert.NoFileExists(t, path)
}

func TestSavedContexts_DeleteFails(t *testing.T) {
	r, dir := savedContextsFixture(t)
	files := r.contexts["m"]
	// A directory that is not empty cannot be removed.
	path := filepath.Join(dir, files.name(1))
	require.NoError(t, os.MkdirAll(filepath.Join(path, "x"), 0o700))
	files.saved(scheduler.SavedContext{Model: "m", Conversation: 1, Tokens: 100}, 10)

	assert.Error(t, r.DeleteSavedContext(t.Context(), "m", scheduler.ConversationID(1)))
	status, err := r.SavedContexts(t.Context(), "m")
	require.NoError(t, err)
	assert.Len(t, status.Saved, 1)
	assert.Equal(t, int64(10), status.UsedBytes)

	require.NoError(t, os.RemoveAll(path))
	require.NoError(t, r.DeleteSavedContext(t.Context(), "m", scheduler.ConversationID(1)), "a file already gone is not an error")
}
