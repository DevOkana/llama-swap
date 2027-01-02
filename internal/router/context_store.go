package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

// contextFiles keeps one model's saved contexts in the directory its
// llama-server was given with --slot-save-path, within a size limit. The files
// belong to this process: conversations are identified by a fingerprint that
// means nothing to the next one.
type contextFiles struct {
	dir    string
	prefix string
	limit  int64

	mu    sync.Mutex
	files []contextFile // oldest use first
	used  int64
	// written and tokens give the size of a token, to make room beforehand.
	written, tokens float64
}

type contextFile struct {
	conversation uint64
	bytes        int64
	tokens       int
	client       string
	savedAt      time.Time
}

const contextFileSuffix = ".context"

// newContextFiles returns nil for a model that does not save contexts. ownDir
// is llama-swap's own directory, created when the model uses it; a directory
// the operator named must exist.
func newContextFiles(modelID string, model config.ModelConfig, ownDir string) (*contextFiles, error) {
	if model.Placement == nil || model.Placement.SavedContextsMiB <= 0 {
		return nil, nil
	}
	dir := config.SlotSavePath(model)
	if ownDir != "" && filepath.Clean(dir) == filepath.Clean(ownDir) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("model %q: creating the saved contexts directory: %w", modelID, err)
		}
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("model %q: --slot-save-path: %w", modelID, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("model %q: --slot-save-path %s is not a directory", modelID, dir)
	}
	h := fnv.New64a()
	h.Write([]byte(modelID))
	c := &contextFiles{
		dir:    dir,
		prefix: fmt.Sprintf("llama-swap-%016x-", h.Sum64()),
		limit:  model.Placement.SavedContextsMiB << 20,
	}
	c.removeAll()
	return c, nil
}

// removeAll deletes every file of this model, including those a crashed
// process left behind.
func (c *contextFiles) removeAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), c.prefix) && strings.HasSuffix(entry.Name(), contextFileSuffix) {
			os.Remove(filepath.Join(c.dir, entry.Name()))
		}
	}
	c.files, c.used = nil, 0
}

func (c *contextFiles) name(conversation uint64) string {
	return fmt.Sprintf("%s%016x%s", c.prefix, conversation, contextFileSuffix)
}

// forget drops one file. c.mu must be held.
func (c *contextFiles) forget(conversation uint64) {
	for i, f := range c.files {
		if f.conversation == conversation {
			c.files = append(c.files[:i:i], c.files[i+1:]...)
			c.used -= f.bytes
			break
		}
	}
	os.Remove(filepath.Join(c.dir, c.name(conversation)))
}

// shrink drops the oldest files until used plus extra fits the limit. c.mu
// must be held.
func (c *contextFiles) shrink(extra int64) (dropped []uint64) {
	for len(c.files) > 0 && c.used+extra > c.limit {
		oldest := c.files[0].conversation
		c.forget(oldest)
		dropped = append(dropped, oldest)
	}
	return dropped
}

// makeRoom prepares for saving a context of this many tokens.
func (c *contextFiles) makeRoom(conversation uint64, tokens int) (dropped []uint64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	need := int64(0)
	if c.tokens > 0 {
		need = int64(float64(tokens) * c.written / c.tokens)
	}
	if need > c.limit {
		return nil, fmt.Errorf("context of %d tokens is larger than savedContextsMiB", tokens)
	}
	c.forget(conversation)
	dropped = append(c.shrink(need), conversation)
	usage, err := disk.Usage(c.dir)
	if err != nil {
		return dropped, fmt.Errorf("free space of %s: %w", c.dir, err)
	}
	// Before the first save its size is unknown, so ask for the whole limit.
	if need == 0 {
		need = c.limit - c.used
	}
	if int64(usage.Free) < need {
		return dropped, fmt.Errorf("not enough free space in %s", c.dir)
	}
	return dropped, nil
}

func (c *contextFiles) saved(kept scheduler.SavedContext, bytes int64) (dropped []uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files = append(c.files, contextFile{kept.Conversation, bytes, kept.Tokens, kept.Client, time.Now()})
	c.used += bytes
	c.written += float64(bytes)
	c.tokens += float64(kept.Tokens)
	return c.shrink(0)
}

func (c *contextFiles) drop(conversation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forget(conversation)
}

// moveContexts carries out a scheduler.ContextMove before the request is
// served. Any failure leaves the request to be read normally. A client that
// leaves does not interrupt a move: the backend would finish writing a file
// nobody accounts for.
func (b *baseRouter) moveContexts(ctx context.Context, server http.Handler, move *scheduler.ContextMove) {
	if move == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	report := func(moved scheduler.ContextMoved) {
		if moved.Err != nil {
			b.logger.Debugf("%s: context of %s not moved: %v", b.name, moved.Context.Model, moved.Err)
		}
		if fifo, ok := b.schedule.(*scheduler.FIFO); ok {
			b.runControl(b.shutdownCtx, func() { fifo.OnContextMoved(moved) })
		}
	}
	if save := move.Save; save != nil {
		files := b.contexts[save.Model]
		if files == nil {
			return
		}
		moved := scheduler.ContextMoved{Context: *save}
		moved.Dropped, moved.Err = files.makeRoom(save.Conversation, save.Tokens)
		if moved.Err == nil {
			start := time.Now()
			var size int64
			size, moved.Err = slotAction(ctx, server, move.Slot, "save", files.name(save.Conversation))
			moved.Took = time.Since(start)
			if moved.Err == nil {
				dropped := files.saved(*save, size)
				// The earlier copy was replaced, not lost.
				moved.Dropped = append(moved.Dropped[:len(moved.Dropped)-1], dropped...)
			} else {
				files.drop(save.Conversation)
			}
		}
		report(moved)
	}
	if restore := move.Restore; restore != nil {
		files := b.contexts[restore.Model]
		if files == nil {
			return
		}
		moved := scheduler.ContextMoved{Context: *restore, Restore: true}
		start := time.Now()
		_, moved.Err = slotAction(ctx, server, move.Slot, "restore", files.name(restore.Conversation))
		moved.Took = time.Since(start)
		if moved.Err != nil {
			files.drop(restore.Conversation)
			moved.Dropped = []uint64{restore.Conversation}
		}
		report(moved)
	}
}

// slotAction asks llama-server to save or restore a slot and returns the bytes
// it moved.
func slotAction(ctx context.Context, server http.Handler, slot int, action, filename string) (int64, error) {
	body, err := json.Marshal(map[string]string{"filename": filename})
	if err != nil {
		return 0, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("/slots/%d?action=%s", slot, action), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	r.Header.Set("Content-Type", "application/json")
	w := &bufferedResponse{header: make(http.Header)}
	server.ServeHTTP(w, r)
	if w.status != 0 && w.status != http.StatusOK {
		return 0, fmt.Errorf("%s slot %d: status %d", action, slot, w.status)
	}
	var result struct {
		Written int64 `json:"n_written"`
		Read    int64 `json:"n_read"`
	}
	if err := json.Unmarshal(w.body.Bytes(), &result); err != nil {
		return 0, fmt.Errorf("%s slot %d: %w", action, slot, err)
	}
	size := max(result.Written, result.Read)
	if size <= 0 {
		return 0, fmt.Errorf("%s slot %d moved nothing", action, slot)
	}
	return size, nil
}

type bufferedResponse struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (w *bufferedResponse) Header() http.Header         { return w.header }
func (w *bufferedResponse) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *bufferedResponse) WriteHeader(status int) {
	if status >= 200 && w.status == 0 {
		w.status = status
	}
}
