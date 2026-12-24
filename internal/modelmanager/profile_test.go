package modelmanager

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
	"gopkg.in/yaml.v3"
)

func TestDeclaredCapabilities(t *testing.T) {
	header := func(arch string, meta map[string]any) *ggufHeader { return &ggufHeader{Arch: arch, Meta: meta} }
	chat := func(s string) map[string]any { return map[string]any{"tokenizer.chat_template": s} }
	projector := func(meta map[string]any) *ggufHeader { return header("clip", meta) }
	for name, tc := range map[string]struct {
		model, projector *ggufHeader
		tags             []string
		want             []string
	}{
		"plain text":          {model: header("llama", chat("{{ messages }}"))},
		"template":            {model: header("qwen3", chat("{% if tools %}{% endif %}<think>")), want: []string{"tools", "reasoning"}},
		"repository tags":     {model: header("llama", nil), tags: []string{"function-calling", "reasoning"}, want: []string{"tools", "reasoning"}},
		"old projector":       {model: header("llama", nil), projector: projector(nil), want: []string{"vision"}},
		"audio projector":     {model: header("llama", nil), projector: projector(map[string]any{"clip.has_audio_encoder": true}), want: []string{"audio"}},
		"both inputs":         {model: header("llama", nil), projector: projector(map[string]any{"clip.has_vision_encoder": true, "clip.has_audio_encoder": true}), want: []string{"vision", "audio"}},
		"vision tag only":     {model: header("llama", nil), tags: []string{"image-text-to-text"}},
		"embeddings template": {model: header("qwen3", chat("{% if tools %}")), tags: []string{"feature-extraction"}, want: []string{"embeddings"}},
		"embeddings pooling":  {model: header("bert", map[string]any{"bert.pooling_type": uint64(1)}), want: []string{"embeddings"}},
		"reranker pooling":    {model: header("bert", map[string]any{"bert.pooling_type": uint64(4)}), want: []string{"reranker"}},
	} {
		if got := declaredCapabilities(tc.model, tc.projector, tc.tags); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestApplyCapabilitiesKeepsOtherKeys(t *testing.T) {
	caps := map[string]any{"context": 4096, "tools": true, "in": []any{"text", "video"}, "reasoning_efforts": []any{"low"}}
	applyCapabilities(caps, map[string]bool{"tools": false, "vision": true, "reasoning": false})
	want := map[string]any{"context": 4096, "in": []string{"text", "image", "video"}, "out": []string{"text"}}
	if !reflect.DeepEqual(caps, want) {
		t.Fatalf("got %v, want %v", caps, want)
	}
}

func TestUsableTags(t *testing.T) {
	got := usableTags("text-generation", []string{"gguf", "text-generation", "license:apache-2.0", "${env.TOKEN}", "a,b", "", "base_model:Qwen/Qwen3"})
	if want := []string{"text-generation", "gguf", "license:apache-2.0", "base_model:Qwen/Qwen3"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestProfileReadsFileAndRepository(t *testing.T) {
	root := tempDir(t)
	repoDir := filepath.Join(root, "owner", "repo")
	if err := os.MkdirAll(repoDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, meta := range map[string][]kv{
		"model.gguf":  {{"general.architecture", 8, "qwen3"}, {"tokenizer.chat_template", 8, "{% if tools %}<think>"}},
		"mmproj.gguf": {{"general.architecture", 8, "clip"}, {"clip.has_vision_encoder", 7, true}},
	} {
		if err := os.WriteFile(filepath.Join(repoDir, name), buildGGUF(t, meta, nil), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path != "/api/models/owner/repo" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"sha":"` + strings.Repeat("a", 40) + `","pipeline_tag":"image-text-to-text","tags":["gguf","license:mit"]}`))
	}))
	defer hub.Close()
	m := New("", "", nil)
	m.hf = &hfClient{base: hub.URL, token: func() string { return "" }, http: hub.Client()}
	model := filepath.Join(repoDir, "model.gguf")
	cfg := config.Config{
		ModelManager: config.ModelManagerConfig{Dirs: []config.ModelManagerDir{{ID: "models", Path: root}}},
		Models:       map[string]config.ModelConfig{"m": {Cmd: "llama-server --model " + model}},
	}
	profile := func(req profileRequest) (int, modelProfile) {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		m.handleProfile(rec, httptest.NewRequest("POST", "/profile", bytes.NewReader(body)), cfg)
		var out modelProfile
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	source := modelSource{Repo: "owner/repo", Tags: []string{"image-text-to-text", "gguf", "license:mit"}}
	code, got := profile(profileRequest{Dir: "models", Repo: "owner/repo", File: "model.gguf", MMProj: "mmproj.gguf"})
	if want := (modelProfile{Source: source, Capabilities: []string{"tools", "reasoning", "vision"}}); code != 200 || !reflect.DeepEqual(got, want) {
		t.Fatalf("file: %d %+v", code, got)
	}
	// A registered model finds its repository from where the file was saved.
	code, got = profile(profileRequest{ID: "m"})
	if want := (modelProfile{Source: source, Capabilities: []string{"tools", "reasoning"}}); code != 200 || !reflect.DeepEqual(got, want) {
		t.Fatalf("registered: %d %+v", code, got)
	}
	// Without the repository, the file still says what it can do.
	code, got = profile(profileRequest{ID: "m", Source: "owner/missing"})
	if code != 200 || got.Warning == "" || !got.Source.empty() || !slices.Equal(got.Capabilities, []string{"tools", "reasoning"}) {
		t.Fatalf("missing repository: %d %+v", code, got)
	}
	before := len(asked)
	if _, got = profile(profileRequest{ID: "m", Source: "../../x"}); got.Warning == "" || len(asked) != before {
		t.Fatalf("invalid repository was requested: %v", asked)
	}
	if code, _ = profile(profileRequest{ID: "none"}); code != 400 {
		t.Fatalf("unknown model: %d", code)
	}
}

func TestInsertModelWritesCapabilitiesAndSource(t *testing.T) {
	raw := []byte("models:\n  old:\n    cmd: echo ${PORT}\ngroups:\n  g:\n    members:\n      - old\n")
	p := &RegisterPlan{Name: "new", Group: "g", Cmd: "echo ${PORT}", TTL: 60,
		Capabilities: map[string]any{"tools": true, "in": []string{"text", "image"}, "out": []string{"text"}},
		Source:       modelSource{Repo: "owner/repo", Tags: []string{"gguf", "license:mit"}}}
	got, _, err := insertModel(raw, p, "added")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(bytes.NewReader(got))
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	mc := cfg.Models["new"]
	if !mc.Capabilities.Tools || !slices.Equal(mc.Capabilities.In, []string{"text", "image"}) || !reflect.DeepEqual(configuredSource(mc.Metadata), p.Source) {
		t.Fatalf("model = %+v", mc)
	}
}

func TestEditorCapabilitiesAndSource(t *testing.T) {
	_, path, _, _ := newTestManager(t, true, []string{"secret"})
	raw := strings.Replace(sampleConfig, "ttl: 900", "ttl: 900\n    capabilities: {context: 4096, tools: true}\n    metadata: {owner: me}", 1)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	n := child(child(doc.Content[0], "models"), "a")
	form := newEditForm("a", []byte(raw), n, cfg, fileGroupSpecs([]byte(raw)), editTemplates(doc.Content[0], cfg.ModelManager), false)
	if form.Values["capabilities.tools"] != "true" || form.Values["capabilities.vision"] != "false" || form.Values["source.repo"] != "" {
		t.Fatalf("values = %v", form.Values)
	}
	patch := func(changes map[string]string) (config.ModelConfig, error) {
		next, err := form.patch([]byte(raw), n, cfg, fileGroupSpecs([]byte(raw)), editTemplates(doc.Content[0], cfg.ModelManager), changes)
		if err != nil {
			return config.ModelConfig{}, err
		}
		loaded, err := config.LoadConfigFromReader(bytes.NewReader(next))
		return loaded.Models["a"], err
	}
	mc, err := patch(map[string]string{"capabilities.tools": "false", "capabilities.reasoning": "true", "context": "8192", "source.repo": "owner/repo", "source.tags": "gguf, license:mit"})
	if err != nil {
		t.Fatal(err)
	}
	if mc.Capabilities.Tools || !mc.Capabilities.Reasoning || mc.Capabilities.Context != 8192 || mc.Metadata["owner"] != "me" ||
		!reflect.DeepEqual(configuredSource(mc.Metadata), modelSource{Repo: "owner/repo", Tags: []string{"gguf", "license:mit"}}) {
		t.Fatalf("model = %+v", mc)
	}
	for _, bad := range []map[string]string{{"capabilities.tools": "maybe"}, {"capabilities.fly": "true"}, {"source.repo": "../x"}, {"source.tags": "gguf, gguf"}, {"source.tags": "${env.HOME}"}} {
		if _, err := patch(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
