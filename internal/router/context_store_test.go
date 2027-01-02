package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

func contextFilesFixture(t *testing.T, limitMiB int64) (*contextFiles, string) {
	t.Helper()
	dir := t.TempDir()
	model := config.ModelConfig{
		Cmd:       fmt.Sprintf("llama-server --slot-save-path %q", filepath.ToSlash(dir)),
		Placement: &config.ModelPlacement{SavedContextsMiB: limitMiB},
	}
	files, err := newContextFiles("m", model, "")
	require.NoError(t, err)
	require.NotNil(t, files)
	return files, dir
}

func fileCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	return len(entries)
}

// slotServer writes slot files of a fixed size as llama-server does.
func slotServer(t *testing.T, dir string, size int, calls *[]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("action")
		*calls = append(*calls, r.URL.Path+" "+action)
		var body struct{ Filename string }
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, filepath.Base(body.Filename), body.Filename)
		path := filepath.Join(dir, body.Filename)
		if action == "save" {
			require.NoError(t, os.WriteFile(path, make([]byte, size), 0o600))
			fmt.Fprintf(w, `{"n_written":%d}`, size)
			return
		}
		if _, err := os.Stat(path); err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"n_read":%d}`, size)
	})
}

func TestContextFiles_StayWithinTheLimit(t *testing.T) {
	files, dir := contextFilesFixture(t, 3)
	b := &baseRouter{logger: logmon.NewWriter(t.Output()), contexts: map[string]*contextFiles{"m": files}}
	var calls []string
	server := slotServer(t, dir, 1<<20, &calls)
	for c := uint64(1); c <= 5; c++ {
		b.moveContexts(t.Context(), server, &scheduler.ContextMove{Slot: 1, Save: &scheduler.SavedContext{Model: "m", Conversation: c, Tokens: 100}})
	}
	assert.Equal(t, 3, fileCount(t, dir))
	assert.Equal(t, "/slots/1 save", calls[0])
	assert.NoFileExists(t, filepath.Join(dir, files.name(1)), "the oldest goes first")
	assert.FileExists(t, filepath.Join(dir, files.name(5)))

	_, err := files.makeRoom(9, 1000)
	assert.Error(t, err, "larger than the whole limit")
	assert.Equal(t, 3, fileCount(t, dir), "and it costs nobody their context")

	files.removeAll()
	assert.Zero(t, fileCount(t, dir))
}

func TestContextFiles_ClearsOnlyItsOwnLeftovers(t *testing.T) {
	files, dir := contextFilesFixture(t, 3)
	other := filepath.Join(dir, "mine.bin")
	require.NoError(t, os.WriteFile(other, nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, files.name(7)), nil, 0o600))
	files.removeAll()
	assert.FileExists(t, other)
	assert.Equal(t, 1, fileCount(t, dir))
}

func TestContextFiles_FailedRestoreIsDropped(t *testing.T) {
	files, dir := contextFilesFixture(t, 3)
	b := &baseRouter{logger: logmon.NewWriter(t.Output()), contexts: map[string]*contextFiles{"m": files}}
	var calls []string
	server := slotServer(t, dir, 10, &calls)
	context := &scheduler.SavedContext{Model: "m", Conversation: 1, Tokens: 100}
	b.moveContexts(t.Context(), server, &scheduler.ContextMove{Save: context})
	require.NoError(t, os.Remove(filepath.Join(dir, files.name(1))))
	b.moveContexts(t.Context(), server, &scheduler.ContextMove{Restore: context})
	assert.Equal(t, []string{"/slots/0 save", "/slots/0 restore"}, calls)
	assert.Zero(t, files.used)
}

func TestContextFiles_OffUnlessConfigured(t *testing.T) {
	files, err := newContextFiles("m", config.ModelConfig{Cmd: "llama-server --slot-save-path /x", Placement: &config.ModelPlacement{}}, "")
	require.NoError(t, err)
	assert.Nil(t, files)
}

func TestContextFiles_CreatesItsOwnDirectory(t *testing.T) {
	store := &config.Store{Path: filepath.Join(t.TempDir(), "swap.db")}
	models := map[string]config.ModelConfig{
		"m": {Cmd: "llama-server --port 1 # last", Placement: &config.ModelPlacement{SavedContextsMiB: 1}},
		"n": {Cmd: "llama-server --port 2", Placement: &config.ModelPlacement{}},
	}
	out, err := config.WithContextDefaults(models, store)
	require.NoError(t, err)
	require.Equal(t, filepath.ToSlash(store.ContextsPath()), config.SlotSavePath(out["m"]))
	require.Equal(t, models["n"].Cmd, out["n"].Cmd)
	require.NotContains(t, models["m"].Cmd, "--slot-save-path", "the configured command must not change")

	files, err := newContextFiles("m", out["m"], store.ContextsPath())
	require.NoError(t, err)
	require.NotNil(t, files)
	require.DirExists(t, store.ContextsPath())

	_, err = config.WithContextDefaults(models, nil)
	require.ErrorContains(t, err, "store.path")
}
