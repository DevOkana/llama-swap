package modelmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mostlygeek/llama-swap/internal/config"
)

// capabilityNames are the abilities the manager can declare for a model.
var capabilityNames = []string{"tools", "reasoning", "vision", "audio", "embeddings", "reranker"}

const maxSourceTags = 64

var (
	sourceTagRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._:/+()-]{0,127}$`)
	toolsRe     = regexp.MustCompile(`\btools\b`)
)

// modelSource is what the repository a model came from says about it. It is
// kept in the model's metadata, so /v1/models publishes it as well.
type modelSource struct {
	Repo string   `json:"repo,omitempty"`
	Tags []string `json:"tags,omitempty"`
}

func (s modelSource) empty() bool { return s.Repo == "" && len(s.Tags) == 0 }

func (s modelSource) validate() error {
	if s.Repo != "" && !validRepo(s.Repo) {
		return errors.New("invalid source repository")
	}
	if len(s.Tags) > maxSourceTags {
		return fmt.Errorf("too many repository tags: at most %d", maxSourceTags)
	}
	for i, tag := range s.Tags {
		if !sourceTagRe.MatchString(tag) || slices.Contains(s.Tags[:i], tag) {
			return fmt.Errorf("invalid or repeated repository tag %q", tag)
		}
	}
	return nil
}

// usableTags keeps the tags that can be written to the configuration. The
// pipeline goes first: it is the repository's own summary of the model.
func usableTags(pipeline string, tags []string) []string {
	var out []string
	for _, tag := range append([]string{pipeline}, tags...) {
		tag = strings.TrimSpace(tag)
		if sourceTagRe.MatchString(tag) && !slices.Contains(out, tag) && len(out) < maxSourceTags {
			out = append(out, tag)
		}
	}
	return out
}

func capabilityList(names []string) error {
	for i, name := range names {
		if !slices.Contains(capabilityNames, name) || slices.Contains(names[:i], name) {
			return fmt.Errorf("unknown or repeated capability %q", name)
		}
	}
	return nil
}

// applyCapabilities sets the named abilities in a capabilities block and
// leaves its other keys, such as context or voices, as they are.
func applyCapabilities(caps map[string]any, changes map[string]bool) {
	set := func(key string, on bool) {
		if on {
			caps[key] = true
		} else {
			delete(caps, key)
		}
	}
	inputs := map[string]string{"vision": "image", "audio": "audio"}
	for name, on := range changes {
		modality, isInput := inputs[name]
		if !isInput {
			set(name, on)
			if name == "reasoning" && !on {
				for _, key := range []string{"reasoning_efforts", "reasoningEfforts", "reasoning_effort_levels"} {
					delete(caps, key)
				}
			}
			continue
		}
		in := capabilityInputs(caps)
		in = slices.DeleteFunc(in, func(s string) bool { return s == modality })
		if on {
			if len(in) == 0 {
				in = append(in, "text")
			}
			in = append(in, modality)
			if caps["out"] == nil {
				caps["out"] = []string{"text"}
			}
		}
		slices.SortFunc(in, func(a, b string) int { return modalityRank(a) - modalityRank(b) })
		if len(in) == 0 {
			delete(caps, "in")
		} else {
			caps["in"] = in
		}
	}
}

func modalityRank(name string) int {
	return slices.Index([]string{"text", "image", "audio", "video"}, name)
}

func capabilityInputs(caps map[string]any) []string {
	switch in := caps["in"].(type) {
	case []string:
		return slices.Clone(in)
	case []any:
		var out []string
		for _, value := range in {
			if s, ok := value.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func hasCapability(caps config.ModelCapConfig, name string) bool {
	switch name {
	case "tools":
		return caps.Tools
	case "reasoning":
		return caps.SupportsReasoning()
	case "vision":
		return slices.Contains(caps.In, "image")
	case "audio":
		return slices.Contains(caps.In, "audio")
	case "embeddings":
		return caps.Embeddings
	case "reranker":
		return caps.Reranker
	}
	return false
}

// declaredCapabilities reads what a model says about itself: its repository's
// tags, its chat template and the inputs of the projector it is started with.
func declaredCapabilities(header, projector *ggufHeader, tags []string) []string {
	tagged := func(names ...string) bool {
		return slices.ContainsFunc(tags, func(tag string) bool {
			return slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(tag, name) })
		})
	}
	// llama.cpp pooling types: 1 to 3 give one vector per text, 4 ranks.
	pooling := metaInt(header.Meta, header.Arch+".pooling_type")
	if pooling == 4 || tagged("text-ranking") {
		return []string{"reranker"}
	}
	if pooling > 0 || tagged("feature-extraction", "sentence-similarity") {
		return []string{"embeddings"}
	}
	out := []string{}
	chat := strings.ToLower(metaStringValue(header.Meta["tokenizer.chat_template"]))
	if toolsRe.MatchString(chat) || tagged("function-calling", "tool-use", "tool-calling") {
		out = append(out, "tools")
	}
	if templateReasons(chat) || tagged("reasoning", "thinking") {
		out = append(out, "reasoning")
	}
	if projector != nil {
		vision, hasVision := projector.Meta["clip.has_vision_encoder"].(bool)
		audio, _ := projector.Meta["clip.has_audio_encoder"].(bool)
		if vision || !hasVision && !audio {
			out = append(out, "vision")
		}
		if audio {
			out = append(out, "audio")
		}
	}
	return out
}

func templateReasons(chat string) bool {
	return strings.Contains(chat, "enable_thinking") || strings.Contains(chat, "<think>") || strings.Contains(chat, "reasoning_effort")
}

type profileRequest struct {
	ID     string `json:"id"` // a registered model, or the file below
	Dir    string `json:"dir"`
	Repo   string `json:"repo"`
	File   string `json:"file"`
	MMProj string `json:"mmproj"`
	Source string `json:"source"` // repository to read instead of the file's own
}

type modelProfile struct {
	Source       modelSource `json:"source"`
	Capabilities []string    `json:"capabilities"`
	// Warning says why the repository could not be read. What the file itself
	// declares is still returned.
	Warning string `json:"warning,omitempty"`
}

func (m *Manager) handleProfile(w http.ResponseWriter, r *http.Request, cfg config.Config) {
	var req profileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	model, projector, repo, err := profileFiles(cfg, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	header, err := localHeader(model)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("cannot inspect GGUF: %w", err))
		return
	}
	var projHeader *ggufHeader
	if projector != "" {
		if projHeader, err = localHeader(projector); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("cannot inspect projector: %w", err))
			return
		}
	}
	if req.Source != "" {
		repo = req.Source
	} else if repo == "" {
		repo = modelRepository(header.Meta)
	}
	var out modelProfile
	if repo != "" {
		out.Source.Tags, err = m.repoTags(r.Context(), repo)
		if err != nil {
			out.Warning = err.Error()
		} else {
			out.Source.Repo = repo
		}
	}
	out.Capabilities = declaredCapabilities(header, projHeader, out.Source.Tags)
	writeJSON(w, http.StatusOK, out)
}

func (m *Manager) repoTags(ctx context.Context, repo string) ([]string, error) {
	info, err := m.hf.repoInfo(ctx, repo)
	if err != nil {
		return nil, err
	}
	return info.Tags, nil
}

// profileFiles resolves the request to local paths and the repository they
// came from, which downloads keep as <dir>/<owner>/<repo>/<file>.
func profileFiles(cfg config.Config, req profileRequest) (model, projector, repo string, err error) {
	if req.ID == "" {
		dir, ok := findDir(cfg.ModelManager, req.Dir)
		if !ok || dir.Kind == "assets" {
			return "", "", "", errors.New("unknown model directory")
		}
		if model, err = localTargetPath(dir, req.Repo, req.File); err != nil {
			return "", "", "", err
		}
		if req.MMProj != "" {
			projector, err = localTargetPath(dir, req.Repo, req.MMProj)
		}
		return model, projector, req.Repo, err
	}
	mc, ok := cfg.Models[req.ID]
	if !ok {
		return "", "", "", errors.New("unknown model")
	}
	model, projector, _, _ = launchArgs(mc.Cmd)
	if model == "" {
		return "", "", "", errors.New("this model is not started from a local GGUF file")
	}
	if source := configuredSource(mc.Metadata); source.Repo != "" {
		return model, projector, source.Repo, nil
	}
	for _, dir := range cfg.ModelManager.Dirs {
		rel, relErr := filepath.Rel(dir.Path, model)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > 2 && validRepo(parts[0]+"/"+parts[1]) {
			return model, projector, parts[0] + "/" + parts[1], nil
		}
	}
	return model, projector, "", nil
}

func configuredSource(metadata map[string]any) modelSource {
	var out modelSource
	raw, err := json.Marshal(metadata["source"])
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return modelSource{}
	}
	return out
}
