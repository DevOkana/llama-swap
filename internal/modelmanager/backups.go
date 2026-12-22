package modelmanager

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

type configBackup struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modifiedAt"`
	Latest     bool      `json:"latest"`
}

// configBackups only recognizes the names made by backupConfig. The opaque
// identity includes file metadata so a replaced file cannot reuse a selection.
func configBackups(root *os.Root, base string) ([]configBackup, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	pattern := regexp.MustCompile("^" + regexp.QuoteMeta(base) + `\.bak-manager-([0-9]{8}-[0-9]{6})-([0-9]{1,10})$`)
	backups := make([]configBackup, 0)
	for _, entry := range entries {
		name := entry.Name()
		match := pattern.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		if _, err := time.Parse("20060102-150405", match[1]); err != nil {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		file := storageFile{path: name, info: info, id: identityOf(name, info), dev: filesystemID(info, name)}
		sum := sha256.Sum256([]byte(name + "\x00" + storageIdentity(file)))
		backups = append(backups, configBackup{ID: hex.EncodeToString(sum[:]), Name: name, Size: info.Size(), ModifiedAt: info.ModTime()})
	}
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].ModifiedAt.Equal(backups[j].ModifiedAt) {
			return backups[i].Name > backups[j].Name
		}
		return backups[i].ModifiedAt.After(backups[j].ModifiedAt)
	})
	if len(backups) > 0 {
		backups[0].Latest = true
	}
	return backups, nil
}

func (m *Manager) openBackupRoot() (*os.Root, string, error) {
	if m.configPath == "" {
		return nil, "", fmt.Errorf("configuration file is not available")
	}
	path, err := filepath.EvalSymlinks(m.configPath)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	return root, filepath.Base(path), err
}

func (m *Manager) handleConfigBackups(w http.ResponseWriter, r *http.Request, actor string) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	root, base, err := m.openBackupRoot()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	defer root.Close()
	backups, err := configBackups(root, base)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"backups": backups})
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 256 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("select between 1 and 256 backups"))
		return
	}
	byID := make(map[string]configBackup, len(backups))
	for _, backup := range backups {
		byID[backup.ID] = backup
	}
	selected := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		backup, ok := byID[id]
		if !ok || backup.Latest || selected[id] {
			writeErr(w, http.StatusConflict, fmt.Errorf("backup selection changed or includes the latest backup"))
			return
		}
		selected[id] = true
	}
	for _, id := range req.IDs {
		backup := byID[id]
		// Check the selected file again immediately before unlinking it.
		current, err := configBackups(root, base)
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		found := false
		for _, item := range current {
			if item.ID == id && !item.Latest {
				found = true
				break
			}
		}
		if !found {
			writeErr(w, http.StatusConflict, fmt.Errorf("backup selection changed"))
			return
		}
		if err := root.Remove(backup.Name); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		m.audit(actor, "config-backup-delete", map[string]any{"name": backup.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(req.IDs)})
}
