package config

import (
	"strings"
	"testing"
)

func TestConfig_ValidateExtraListen(t *testing.T) {
	for _, tc := range []struct {
		addrs []string
		ok    bool
	}{
		{nil, true},
		{[]string{":9000", "127.0.0.1:9001", "[::1]:9002", "host.example:9003"}, true},
		{[]string{"9000"}, false},
		{[]string{":0"}, false},
		{[]string{":70000"}, false},
		{[]string{":http"}, false},
		{[]string{"unix:///run/a.sock"}, false},
		{[]string{"http://127.0.0.1:80"}, false},
		{[]string{":9000", ":9000"}, false},
	} {
		if err := ValidateExtraListen(tc.addrs); (err == nil) != tc.ok {
			t.Errorf("%q: %v", tc.addrs, err)
		}
	}
}

func TestConfig_OnlyLiveOptionsDiffer(t *testing.T) {
	load := func(text string) Config {
		t.Helper()
		c, err := LoadConfigFromReader(strings.NewReader("models:\n  a:\n    cmd: x --port ${PORT}\npeers:\n  p:\n    proxy: http://127.0.0.1:1\n    apiKey: one\n    models: [b]\n" + text))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	base := load("")
	for text, want := range map[string]bool{
		"":                                    false,
		"watchConfig: true\n":                 true,
		"extraListen: [':9000']\n":            true,
		"globalTTL: 5\n":                      false,
		"watchConfig: true\nglobalTTL: 5\n":   false,
		"watchConfig: true\napiKeys: [key]\n": false,
	} {
		if got := OnlyLiveOptionsDiffer(base, load(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
