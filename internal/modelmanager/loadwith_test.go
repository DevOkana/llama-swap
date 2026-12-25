package modelmanager

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
)

func TestEditor_LoadWith(t *testing.T) {
	m, path, _, _ := newTestManager(t, true, []string{"secret"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	form := editForm{}
	if err := json.Unmarshal(call(m, "GET", "/api/manager/edit?id=a", "secret", nil, nil).Body.Bytes(), &form); err != nil {
		t.Fatal(err)
	}
	if value, ok := form.Values["loadWith"]; !ok || value != "" {
		t.Fatalf("loadWith = %q, %v", value, ok)
	}
	for _, bad := range []string{"a", "zz", "b, b"} {
		if w := call(m, "POST", "/api/manager/edit/preview", "secret", editRequest{ID: "a", Base: sha(raw), Changes: map[string]string{"loadWith": bad}}, nil); w.Code != 400 {
			t.Errorf("%q: %d %s", bad, w.Code, w.Body.String())
		}
	}
	if w := call(m, "POST", "/api/manager/edit/preview", "secret", editRequest{ID: "a", Base: sha(raw), Changes: map[string]string{"loadWith": "b, c"}}, nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	next, err := setRouting([]byte(sampleConfig), routingRequest{fields: map[string]map[string]string{"a": {"loadWith": `["b","c"]`}}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(string(next)))
	if err != nil || strings.Join(cfg.Models["a"].LoadWith, ",") != "b,c" {
		t.Fatalf("%v %v", cfg.Models["a"].LoadWith, err)
	}
}

func TestModelManager_RemoveModelsCleansLoadWith(t *testing.T) {
	base := "models:\n  a:\n    cmd: x ${PORT}\n    loadWith: %s\n    ttl: 5\n  b:\n    cmd: x ${PORT}\n  c:\n    cmd: x ${PORT}\n"
	for list, want := range map[string]string{
		`["b","c"] # pair`:       `loadWith: ["c"] # pair`,
		`["b"]`:                  `loadWith: []`,
		"\n      - b\n      - c": "loadWith: \n      - c\n",
		"\n      - b":            "loadWith: \n    ttl: 5",
	} {
		out, err := removeModels([]byte(strings.Replace(base, "%s", list, 1)), []string{"b"})
		if err != nil {
			t.Errorf("%q: %v", list, err)
			continue
		}
		if !strings.Contains(string(out), want) || !strings.Contains(string(out), "ttl: 5") {
			t.Errorf("%q:\n%s", list, out)
		}
		if _, err := config.LoadConfigFromReader(strings.NewReader(string(out))); err != nil {
			t.Errorf("%q: %v", list, err)
		}
	}
	if _, err := removeModels([]byte(strings.Replace(base, "%s", "[b,\n      c]", 1)), []string{"b"}); err == nil {
		t.Error("a list written over several lines must be edited by hand")
	}
}

func TestEditor_LoadWithAsGroup(t *testing.T) {
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"a": {LoadWith: []string{"b", "c"}}, "b": {LoadWith: []string{"d", "a"}}, "c": {LoadWith: []string{"a"}}, "d": {},
	}}
	for _, tc := range []struct {
		name, id string
		changes  map[string]string
		want     string
	}{
		{"add a member", "a", map[string]string{"loadWith": "b, c, d"}, `{"a":["b","c","d"],"d":["a"]}`},
		{"drop a member", "a", map[string]string{"loadWith": "c"}, `{"a":["c"],"b":["d"]}`},
		{"empty the group", "a", map[string]string{"loadWith": ""}, `{"a":[],"b":["d"],"c":[]}`},
		{"back to one way", "a", map[string]string{"loadWithBoth": "false"}, `{"b":["d"],"c":[]}`},
		{"one way stays one way", "b", map[string]string{"loadWith": "a, c, d"}, `{"b":["a","c","d"]}`},
		{"new group", "d", map[string]string{"loadWith": "c", "loadWithBoth": "true"}, `{"c":["a","d"],"d":["c"]}`},
		{"unrelated edit", "a", map[string]string{"ttl": "5"}, `null`},
	} {
		form := editForm{ID: tc.id, Values: map[string]string{}, Choices: map[string][]string{}}
		addLoadWithFields(&form, cfg)
		got, err := form.loadWithEdits(cfg, tc.changes)
		if err != nil || inlineJSON(got) != tc.want {
			t.Errorf("%s: %s %v, want %s", tc.name, inlineJSON(got), err, tc.want)
		}
	}
}

func TestEditor_LoadWithAsGroupWritesEveryModel(t *testing.T) {
	m, path, _, _ := newTestManager(t, true, []string{"secret"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edit := editRequest{ID: "a", Base: sha(raw), Changes: map[string]string{"loadWith": "b, c", "loadWithBoth": "true", "name": "Main"}}
	var preview struct{ Preview string }
	w := call(m, "POST", "/api/manager/edit/preview", "secret", edit, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || preview.Preview == "" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	edit.Preview = preview.Preview
	if w := call(m, "POST", "/api/manager/edit/apply", "secret", edit, nil); w.Code != 202 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	want := map[string]string{"a": "b,c", "b": "a", "c": "a"}
	deadline := time.Now().Add(10 * time.Second)
	for {
		cfg, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Models["a"].Name == "Main" {
			for id, list := range want {
				if got := strings.Join(cfg.Models[id].LoadWith, ","); got != list {
					t.Errorf("%s loads %q, want %q", id, got, list)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("edit was not applied")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
