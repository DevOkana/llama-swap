package config

import (
	"slices"
	"strings"
	"testing"
)

func TestConfig_LoadWith(t *testing.T) {
	load := func(list string) (Config, error) {
		return LoadConfigFromReader(strings.NewReader("models:\n  a:\n    cmd: server --port ${PORT}\n    aliases: [me]\n    loadWith: " + list + "\n  b:\n    cmd: server --port ${PORT}\n    aliases: [bee]\n"))
	}
	cfg, err := load("[bee, b]")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Models["a"].LoadWith; !slices.Equal(got, []string{"b"}) {
		t.Fatalf("loadWith = %v, want the model ID once", got)
	}
	for list, want := range map[string]string{"[zz]": "unknown model", "[me]": "the model itself"} {
		if _, err := load(list); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", list, err)
		}
	}
}
