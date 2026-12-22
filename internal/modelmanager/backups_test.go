package modelmanager

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModelManager_ConfigBackups(t *testing.T) {
	m, configPath, _, _ := newTestManager(t, true, []string{"secret"})
	older, err := backupConfig(configPath, []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	latest, err := backupConfig(configPath, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	foreign := configPath + ".bak-manager-not-a-backup"
	if err := os.WriteFile(foreign, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	link := configPath + ".bak-manager-20260101-120000-123"
	if err := os.Symlink(latest, link); err != nil {
		t.Fatal(err)
	}
	list := func() []configBackup {
		t.Helper()
		w := call(m, http.MethodGet, "/api/manager/backups", "secret", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var body struct {
			Backups []configBackup `json:"backups"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Backups
	}
	backups := list()
	if len(backups) != 2 || !backups[0].Latest || backups[0].Name != filepath.Base(latest) || backups[1].Name != filepath.Base(older) || backups[1].Size != 3 {
		t.Fatalf("unexpected list: %+v", backups)
	}
	if w := call(m, http.MethodGet, "/api/manager/backups", "", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", w.Code)
	}
	for _, id := range []string{backups[0].ID, "../../config.yaml", filepath.Base(link), "invented"} {
		w := call(m, http.MethodPost, "/api/manager/backups", "secret", map[string]any{"ids": []string{id}}, nil)
		if w.Code != http.StatusConflict {
			t.Fatalf("id %q: %d %s", id, w.Code, w.Body)
		}
	}
	// An old selection cannot delete a file replaced by a symlink.
	if err := os.Remove(older); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(latest, older); err != nil {
		t.Fatal(err)
	}
	w := call(m, http.MethodPost, "/api/manager/backups", "secret", map[string]any{"ids": []string{backups[1].ID}}, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("replaced symlink: %d %s", w.Code, w.Body)
	}
	if data, err := os.ReadFile(latest); err != nil || string(data) != "new" {
		t.Fatalf("latest changed: %q %v", data, err)
	}
	if err := os.Remove(older); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(older, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(older, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	backups = list()
	w = call(m, http.MethodPost, "/api/manager/backups", "secret", map[string]any{"ids": []string{backups[1].ID}}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if _, err := os.Lstat(older); !os.IsNotExist(err) {
		t.Fatalf("backup remains: %v", err)
	}
	audit, err := os.ReadFile(filepath.Join(filepath.Dir(configPath), "audit.jsonl"))
	if err != nil || !strings.Contains(string(audit), `"action":"config-backup-delete"`) || !strings.Contains(string(audit), filepath.Base(older)) {
		t.Fatalf("audit: %s %v", audit, err)
	}
	if len(list()) != 1 {
		t.Fatal("latest backup was not kept")
	}
}
