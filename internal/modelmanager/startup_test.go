package modelmanager

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
)

func TestStartupOptions_ReplaceKeepsRestOfFile(t *testing.T) {
	const rest = "# top\nmodels:\n  a:\n    cmd: x # keep\n"
	for _, tc := range []struct {
		name, in string
		want     startupOptions
		out      string
	}{
		{"add", rest, startupOptions{[]string{":9000"}, true}, rest + "extraListen:\n    - :9000\nwatchConfig: true\n"},
		{"no final newline", strings.TrimSuffix(rest, "\n"), startupOptions{nil, true}, rest + "watchConfig: true\n"},
		{"replace in the middle", "extraListen: [\":1\",\n  \":2\"]\n\n# about models\nmodels: {}\n", startupOptions{[]string{":3"}, false}, "extraListen:\n    - :3\n\n# about models\nmodels: {}\n"},
		{"remove", "watchConfig: true\nextraListen:\n  - ':1'\n" + rest, startupOptions{}, rest},
		{"unchanged", rest, startupOptions{}, rest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := replaceStartupOptions([]byte(tc.in), tc.want)
			if err != nil || string(out) != tc.out {
				t.Fatalf("error %v\n%s", err, out)
			}
		})
	}
}

func startupManager(t *testing.T, extra, listen string) (*Manager, string, func() string) {
	dir := tempDir(t)
	path := filepath.Join(dir, "config.yaml")
	text := "modelManager:\n  enabled: true\n  apiKeys: [secret]\n" + extra
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	var m *Manager
	m = New(path, "", func() {
		c, err := config.LoadConfig(path)
		if err != nil {
			t.Errorf("load: %v", err)
			return
		}
		m.Attach(c, &fakeRuntime{})
	})
	m.reload()
	m.SetStartup(Startup{Config: path, Listen: listen})
	return m, path, func() string {
		raw, _ := os.ReadFile(path)
		return sha(raw)
	}
}

func TestStartupOptions_SaveReloads(t *testing.T) {
	m, path, current := startupManager(t, "", ":8099")
	if w := call(m, "GET", "/api/manager/settings", "secret", nil, nil); !strings.Contains(w.Body.String(), `"startupOptions":{"extraListen":[],"watchConfig":false}`) {
		t.Fatalf("no extra addresses must be an empty list: %s", w.Body)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	post := func(sum string, opts startupOptions) (int, string) {
		w := call(m, "POST", "/api/manager/startup", "secret", map[string]any{"configSha": sum, "startup": opts}, nil)
		return w.Code, w.Body.String()
	}
	if code, body := post(current(), startupOptions{ExtraListen: []string{addr}}); code != http.StatusBadRequest || !strings.Contains(body, "cannot open") {
		t.Fatalf("taken address: %d %s", code, body)
	}
	l.Close()
	if code, body := post("old", startupOptions{}); code != http.StatusConflict {
		t.Fatalf("stale form: %d %s", code, body)
	}
	if code, body := post(current(), startupOptions{[]string{addr}, true}); code != http.StatusAccepted {
		t.Fatalf("save: %d %s", code, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		cfg, _ := m.state()
		if cfg.WatchConfig && len(cfg.ExtraListen) == 1 && cfg.ExtraListen[0] == addr {
			break
		}
		if time.Now().After(deadline) {
			raw, _ := os.ReadFile(path)
			t.Fatalf("not applied:\n%s", raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var got struct {
		Options startupOptions `json:"startupOptions"`
	}
	w := call(m, "GET", "/api/manager/settings", "secret", nil, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !got.Options.WatchConfig || len(got.Options.ExtraListen) != 1 {
		t.Fatalf("settings: %s", w.Body)
	}
}

func TestStartupOptions_KeepsLocalServiceWithoutKeysLocal(t *testing.T) {
	m, _, _ := startupManager(t, "", "127.0.0.1:8080")
	cfg, _ := m.state()
	if err := m.checkExtraListen(cfg, []string{"0.0.0.0:1"}); err == nil || !strings.Contains(err.Error(), "apiKeys") {
		t.Fatalf("network address without keys: %v", err)
	}
	m, _, _ = startupManager(t, "apiKeys: [k]\n", "127.0.0.1:8080")
	cfg, _ = m.state()
	if err := m.checkExtraListen(cfg, []string{"0.0.0.0:1"}); err != nil && strings.Contains(err.Error(), "apiKeys") {
		t.Fatalf("network address with keys: %v", err)
	}
}
