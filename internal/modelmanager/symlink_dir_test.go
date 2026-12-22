package modelmanager

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
)

func TestModelManager_ResolveLocalWithSymlinkDir(t *testing.T) {
	real := tempDir(t)
	link := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	gguf := filepath.Join(real, "model.gguf")
	_ = os.MkdirAll(filepath.Dir(gguf), 0o755)
	_ = os.WriteFile(gguf, []byte("weights"), 0o644)
	mm := config.ModelManagerConfig{Dirs: []config.ModelManagerDir{{ID: "d", Path: link}}}
	lm, err := resolveLocal(mm, "d", filepath.Join(link, "model.gguf"))
	if err != nil {
		t.Fatalf("resolveLocal rejected symlink dir: %v", err)
	}
	if lm == nil {
		t.Fatal("expected non-nil localModel")
	}
}

func TestModelManager_ResolveLocalWithSymlinkDirSplitShards(t *testing.T) {
	real := tempDir(t)
	link := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	shard1 := filepath.Join(real, "model-00001-of-00002.gguf")
	shard2 := filepath.Join(real, "model-00002-of-00002.gguf")
	for _, f := range []string{shard1, shard2} {
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		_ = os.WriteFile(f, []byte("weights"), 0o644)
	}
	mm := config.ModelManagerConfig{Dirs: []config.ModelManagerDir{{ID: "d", Path: link}}}
	lm, err := resolveLocal(mm, "d", filepath.Join(link, "model-00001-of-00002.gguf"))
	if err != nil {
		t.Fatalf("resolveLocal rejected symlink dir with split shards: %v", err)
	}
	if lm == nil {
		t.Fatal("expected non-nil localModel")
	}
	if len(lm.files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(lm.files))
	}
}

func TestModelManager_UnchangedWithSymlinkDir(t *testing.T) {
	real := tempDir(t)
	link := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	gguf := filepath.Join(real, "model.gguf")
	_ = os.MkdirAll(filepath.Dir(gguf), 0o755)
	_ = os.WriteFile(gguf, []byte("weights"), 0o644)
	mm := config.ModelManagerConfig{Dirs: []config.ModelManagerDir{{ID: "d", Path: link}}}
	lm, err := resolveLocal(mm, "d", filepath.Join(link, "model.gguf"))
	if err != nil {
		t.Fatalf("resolveLocal failed: %v", err)
	}
	if err := lm.unchanged(); err != nil {
		t.Fatalf("unchanged rejected symlink dir: %v", err)
	}
}

func TestModelManager_DeleteWithSymlinkDir(t *testing.T) {
	real := tempDir(t)
	link := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	gguf := filepath.Join(real, "model.gguf")
	_ = os.MkdirAll(filepath.Dir(gguf), 0o755)
	_ = os.WriteFile(gguf, []byte("weights"), 0o644)
	cfgDir := tempDir(t)
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	yamlCfg := `models:
modelManager:
  enabled: true
  apiKeys: [secret]
  dirs:
    - {id: d, path: ` + link + `}
`
	if err := os.WriteFile(cfgPath, []byte(yamlCfg), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := &fakeRuntime{}
	var m *Manager
	m = New(cfgPath, "", func() {
		if c, err := config.LoadConfig(cfgPath); err == nil {
			m.Attach(c, rt)
		}
	})
	m.reload()
	w := call(m, "POST", "/api/manager/local/delete", "secret", localRequest{Dir: "d", Path: filepath.Join(link, "model.gguf")}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete via symlink dir: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(gguf); !os.IsNotExist(err) {
		t.Fatal("file not deleted")
	}
}

func TestModelManager_MoveWithSymlinkDir(t *testing.T) {
	srcReal := tempDir(t)
	srcLink := filepath.Join(t.TempDir(), "src")
	if err := os.Symlink(srcReal, srcLink); err != nil {
		t.Skip(err)
	}
	dst := tempDir(t)
	gguf := filepath.Join(srcReal, "model.gguf")
	_ = os.MkdirAll(filepath.Dir(gguf), 0o755)
	_ = os.WriteFile(gguf, []byte("weights"), 0o644)
	cfgDir := tempDir(t)
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	yamlCfg := fmt.Sprintf(`models:
  "m1":
    cmd: %s
modelManager:
  enabled: true
  apiKeys: [secret]
  dirs:
    - {id: src, path: %s}
    - {id: dst, path: %s}
`, cmdYAML(gguf), srcLink, dst)
	if err := os.WriteFile(cfgPath, []byte(yamlCfg), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := &fakeRuntime{}
	var m *Manager
	m = New(cfgPath, "", func() {
		if c, err := config.LoadConfig(cfgPath); err == nil {
			m.Attach(c, rt)
		}
	})
	m.reload()
	w := call(m, "POST", "/api/manager/local/move", "secret", localRequest{Dir: "src", Path: filepath.Join(srcLink, "model.gguf"), To: "dst"}, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("move via symlink dir: %d %s", w.Code, w.Body)
	}
	var task Task
	_ = json.Unmarshal(w.Body.Bytes(), &task)
	for i := 0; i < 100; i++ {
		for _, x := range m.queue.list() {
			if x.ID == task.ID {
				task = x
			}
		}
		if task.State != TaskQueued && task.State != TaskRunning {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	moved := filepath.Join(dst, "model.gguf")
	if task.State != TaskDone {
		t.Fatalf("task state = %s, error: %s", task.State, task.Error)
	}
	data, err := os.ReadFile(moved)
	if err != nil || string(data) != "weights" {
		t.Fatalf("target %q %v", data, err)
	}
	if _, err := os.Stat(gguf); !os.IsNotExist(err) {
		t.Fatal("source kept after move")
	}
}

func TestModelManager_SymlinkDirSecurityTests(t *testing.T) {
	real := tempDir(t)
	d := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(real, d); err != nil {
		t.Skip(err)
	}
	mm := config.ModelManagerConfig{Dirs: []config.ModelManagerDir{{ID: "d", Path: d}}}
	// .. must not reach a model beside the directory
	_ = os.WriteFile(filepath.Join(filepath.Dir(d), "outside.gguf"), []byte("evil"), 0o644)
	if _, err := resolveLocal(mm, "d", d+"/../outside.gguf"); err == nil {
		t.Fatal("parent traversal via .. accepted in symlink dir")
	}
	// a file in a sibling dir with same prefix
	sibling := d + "-evil"
	_ = os.MkdirAll(sibling, 0o755)
	evil := filepath.Join(sibling, "evil.gguf")
	_ = os.WriteFile(evil, []byte("evil"), 0o644)
	if _, err := resolveLocal(mm, "d", evil); err == nil {
		t.Fatalf("sibling dir with same prefix accepted: %s", evil)
	}
	// an in-root link pointing outside real dir
	other := tempDir(t)
	linkInside := filepath.Join(real, "escape")
	if err := os.Symlink(other, linkInside); err != nil {
		t.Skip(err)
	}
	evilInLink := filepath.Join(d, "escape", "evil.gguf")
	_ = os.WriteFile(evilInLink, []byte("evil"), 0o644)
	// evilInLink is below d as written but resolves to other/evil.gguf
	if _, err := resolveLocal(mm, "d", evilInLink); err == nil {
		t.Fatal("link inside dir pointing outside accepted")
	}
}
