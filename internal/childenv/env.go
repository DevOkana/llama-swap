// Package childenv filters llama-swap credentials from subprocess environments.
package childenv

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
)

var active atomic.Pointer[[]string]

// SetCredentials publishes the credential names from the active configuration.
func SetCredentials(names []string) { active.Store(&names) }

func CredentialNames() []string {
	if names := active.Load(); names != nil {
		return *names
	}
	return nil
}

func key(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// Filter preserves ordinary inherited variables and explicitly requested names.
func Filter(inherited, credentials, allowed []string) []string {
	blocked := map[string]bool{"LLAMA_SWAP_UI_SECRET": true, "LLAMA_SWAP_API_KEY": true}
	for _, name := range credentials {
		blocked[key(name)] = true
	}
	for _, name := range allowed {
		delete(blocked, key(name))
	}
	result := make([]string, 0, len(inherited))
	for _, entry := range inherited {
		name, _, _ := strings.Cut(entry, "=")
		if !blocked[key(name)] {
			result = append(result, entry)
		}
	}
	return result
}

type credentialsKey struct{}

// WithCredentials scopes probes run while loading a candidate configuration.
func WithCredentials(ctx context.Context, names []string) context.Context {
	return context.WithValue(ctx, credentialsKey{}, names)
}

func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	names := CredentialNames()
	if scoped, ok := ctx.Value(credentialsKey{}).([]string); ok {
		names = append(append([]string(nil), names...), scoped...)
	}
	cmd.Env = Filter(cmd.Environ(), names, nil)
	return cmd
}
