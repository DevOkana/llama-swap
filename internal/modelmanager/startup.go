package modelmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
	"gopkg.in/yaml.v3"
)

// startupOptions are the startup options that can change without a restart.
type startupOptions struct {
	ExtraListen []string `json:"extraListen"`
	WatchConfig bool     `json:"watchConfig"`
}

func startupOptionsOf(cfg config.Config) startupOptions {
	return startupOptions{slices.Concat([]string{}, cfg.ExtraListen), cfg.WatchConfig}
}

// ListenStatus is one extraListen address and why it is not open.
type ListenStatus struct {
	Address string `json:"address"`
	Open    bool   `json:"open"`
	Error   string `json:"error,omitempty"`
}

// SetExtraListeners gives the manager the state of the extraListen addresses.
func (m *Manager) SetExtraListeners(status func() []ListenStatus) { m.extraListeners = status }

func (m *Manager) extraListenStatus() []ListenStatus {
	if m.extraListeners == nil {
		return []ListenStatus{}
	}
	return m.extraListeners()
}

func (m *Manager) handleStartupPost(w http.ResponseWriter, r *http.Request, actor string) {
	var req struct {
		ConfigSHA string         `json:"configSha"`
		Startup   startupOptions `json:"startup"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	raw, err := m.readConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if sha(raw) != req.ConfigSHA {
		writeErr(w, http.StatusConflict, errors.New("the config changed since it was loaded; reload"))
		return
	}
	cfg, err := m.snapshot(raw)
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("cannot validate current settings"))
		return
	}
	want := startupOptions{slices.Concat([]string{}, req.Startup.ExtraListen), req.Startup.WatchConfig}
	if err := m.checkExtraListen(cfg, want.ExtraListen); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	check := func(c config.Config) error {
		if !reflect.DeepEqual(startupOptionsOf(c), want) {
			return errors.New("a -config-dir file also sets extraListen or watchConfig; edit them there")
		}
		return nil
	}
	newRaw, err := replaceStartupOptions(raw, want)
	var next config.Config
	if err == nil {
		if next, err = m.loadCandidate(m.configPath, newRaw); err == nil {
			err = check(next)
		}
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := m.queue.add("settings", "startup options", actor, func(ctx context.Context, t *Task) (any, error) {
		releaseConfig, err := m.waitToChange(ctx, t, &next)
		if err != nil {
			return nil, err
		}
		defer releaseConfig()
		backup, err := m.changeConfig(actor, configChange{ctx: ctx, task: t,
			action: "startup",
			edit: func(cur []byte) ([]byte, error) {
				if !bytes.Equal(cur, raw) {
					return nil, errors.New("the config changed while waiting; nothing saved")
				}
				return newRaw, nil
			},
			check:  check,
			done:   func(c config.Config) bool { return reflect.DeepEqual(startupOptionsOf(c), want) },
			detail: map[string]any{"extraListen": want.ExtraListen, "watchConfig": want.WatchConfig},
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"backup": backup}, nil
	})
	if err != nil {
		writeQueueErr(w, t, err)
		return
	}
	writeJSON(w, http.StatusAccepted, t)
}

// checkExtraListen refuses addresses that cannot be opened now, and ones that
// would offer a service kept to this machine to the network without any auth.
func (m *Manager) checkExtraListen(cfg config.Config, want []string) error {
	if err := config.ValidateExtraListen(want); err != nil {
		return err
	}
	main := m.startupFlags().Listen
	local := strings.HasPrefix(main, "unix://") || swaputil.IsLoopbackAddr(main)
	open := !slices.ContainsFunc(cfg.EffectiveAuth(), func(h config.AuthHook) bool { return h.Use != config.AuthHookAllow })
	status := m.extraListenStatus()
	for _, addr := range want {
		if slices.ContainsFunc(status, func(s ListenStatus) bool { return s.Address == addr && s.Open }) {
			continue
		}
		_, port, _ := net.SplitHostPort(addr)
		if local && open && !swaputil.IsLoopbackAddr(addr) {
			return fmt.Errorf("%s is reachable from the network and llama-swap has no API keys; set apiKeys first", addr)
		}
		// The port is free once the address that uses it now is removed.
		if slices.ContainsFunc(status, func(s ListenStatus) bool {
			_, used, _ := net.SplitHostPort(s.Address)
			return s.Open && used == port && !slices.Contains(want, s.Address)
		}) {
			continue
		}
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("cannot open %s: %w", addr, err)
		}
		listener.Close()
	}
	return nil
}

// replaceStartupOptions writes the top-level keys of s, leaving out defaults.
func replaceStartupOptions(raw []byte, s startupOptions) ([]byte, error) {
	var listen, watch string
	if len(s.ExtraListen) > 0 {
		text, err := yaml.Marshal(map[string][]string{"extraListen": s.ExtraListen})
		if err != nil {
			return nil, err
		}
		listen = string(text)
	}
	if s.WatchConfig {
		watch = "watchConfig: true\n"
	}
	out, err := replaceTopLevel(raw, "extraListen", listen)
	if err != nil {
		return nil, err
	}
	if out, err = replaceTopLevel(out, "watchConfig", watch); err != nil {
		return nil, err
	}
	var before, after map[string]any
	if err := yaml.Unmarshal(raw, &before); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(out, &after); err != nil {
		return nil, fmt.Errorf("edited YAML does not parse: %w", err)
	}
	for _, k := range []string{"extraListen", "watchConfig"} {
		delete(before, k)
		delete(after, k)
	}
	if !reflect.DeepEqual(before, after) {
		return nil, errors.New("saving would change other parts of the config; edit it by hand")
	}
	return out, nil
}

// replaceTopLevel replaces the lines of a top-level key with text, which is
// empty to remove it, and appends text when the key is missing.
func replaceTopLevel(raw []byte, key, text string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("config is not a single YAML mapping")
	}
	root := doc.Content[0]
	lines := strings.SplitAfter(string(raw), "\n")
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != key {
			continue
		}
		from, to := root.Content[i].Line, len(lines)+1
		if i+2 < len(root.Content) {
			to = root.Content[i+2].Line
		}
		// Blank lines and unindented comments after the value belong to what follows.
		for to-1 > from {
			if l := lines[to-2]; strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#") {
				break
			}
			to--
		}
		return []byte(strings.Join(lines[:from-1], "") + text + strings.Join(lines[to-1:], "")), nil
	}
	if text == "" {
		return raw, nil
	}
	out := string(raw)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out + text), nil
}
