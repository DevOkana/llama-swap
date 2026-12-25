package config

import (
	"slices"
	"strings"
	"testing"
)

func TestConfig_LoadTogether(t *testing.T) {
	load := func(router, groups string) (Config, error) {
		return LoadConfigFromReader(strings.NewReader("models:\n  a: {cmd: 'x ${PORT}', aliases: [me]}\n  b: {cmd: 'x ${PORT}'}\n  c: {cmd: 'x ${PORT}'}\nrouting:\n  router:\n    use: " + router +
			"\n    settings:\n      capacity: {pools: {ram: 1}}\n      matrix: {vars: {a: a}, sets: {s: a}}\n      groups:\n" + groups))
	}
	pair := "        g: {swap: false, loadTogether: true, members: [a, b]}\n        h: {members: [c]}\n"
	for _, router := range []string{"group", "capacity", "matrix"} {
		cfg, err := load(router, pair)
		if err != nil {
			t.Fatalf("%s: %v", router, err)
		}
		if len(cfg.LoadTogether) != 2 || !slices.Equal(cfg.LoadTogether["b"], []string{"a", "b"}) {
			t.Errorf("%s: %v", router, cfg.LoadTogether)
		}
	}
	for groups, want := range map[string]string{
		"        g: {loadTogether: true, members: [a, b]}\n":                                                                       "swap: false",
		"        g: {swap: false, loadTogether: true, members: [me]}\n":                                                            "not a defined model",
		"        g: {swap: false, loadTogether: true, members: [a, a]}\n":                                                          "more than once",
		"        g: {swap: false, loadTogether: true, members: [a]}\n        h: {swap: false, loadTogether: true, members: [a]}\n": "more than once",
	} {
		if _, err := load("capacity", groups); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", groups, err)
		}
	}
	if cfg, err := load("group", "        g: {swap: false, members: [a, b]}\n"); err != nil || cfg.LoadTogether != nil {
		t.Errorf("off by default: %v %v", cfg.LoadTogether, err)
	}
}
