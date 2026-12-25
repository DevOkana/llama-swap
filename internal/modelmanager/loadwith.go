package modelmanager

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mostlygeek/llama-swap/internal/config"
	"gopkg.in/yaml.v3"
)

// loadWithBoth is the form field that makes a loadWith list work both ways.
const loadWithBoth = "loadWithBoth"

var errLoadWith = errors.New("models that load with this one must be other configured models")

func splitNames(value string) []string {
	list := []string{}
	for _, name := range strings.Split(value, ",") {
		if name = strings.TrimSpace(name); name != "" {
			list = append(list, name)
		}
	}
	return list
}

func addLoadWithFields(f *editForm, cfg config.Config) {
	list := cfg.Models[f.ID].LoadWith
	if slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, ",") }) {
		return
	}
	f.Values["loadWith"] = strings.Join(list, ", ")
	f.Values[loadWithBoth] = fmt.Sprint(len(list) > 0 && !slices.ContainsFunc(list, func(id string) bool {
		return !slices.Contains(cfg.Models[id].LoadWith, f.ID)
	}))
	f.Choices[loadWithBoth] = []string{"false", "true"}
}

// loadWithEdits returns the loadWith list of every model that changes edits:
// f.ID itself and, when the list works both ways before or after the edit,
// the models that gain or lose f.ID in their own.
func (f editForm) loadWithEdits(cfg config.Config, changes map[string]string) (map[string][]string, error) {
	value, listChanged := changes["loadWith"]
	both, bothChanged := changes[loadWithBoth]
	if !listChanged && !bothChanged {
		return nil, nil
	}
	if !listChanged {
		value = f.Values["loadWith"]
	}
	if !bothChanged {
		both = f.Values[loadWithBoth]
	}
	list := splitNames(value)
	for i, name := range list {
		if _, found := cfg.Models[name]; !found || name == f.ID || slices.Contains(list[:i], name) {
			return nil, errLoadWith
		}
	}
	edits := map[string][]string{}
	if listChanged {
		edits[f.ID] = list
	}
	if f.Values[loadWithBoth] == "true" {
		for _, id := range splitNames(f.Values["loadWith"]) {
			if both != "true" || !slices.Contains(list, id) {
				edits[id] = slices.DeleteFunc(slices.Clone(cfg.Models[id].LoadWith), func(name string) bool { return name == f.ID })
			}
		}
	}
	if both == "true" {
		for _, id := range list {
			if theirs := cfg.Models[id].LoadWith; !slices.Contains(theirs, f.ID) {
				edits[id] = append(slices.Clone(theirs), f.ID)
			}
		}
	}
	return edits, nil
}

// dropFromLoadWith removes ids from the loadWith lists of the models that
// stay, marking lines to drop or rewriting them in place.
func dropFromLoadWith(models *yaml.Node, ids, lines []string, drop []bool) error {
	for i := 0; i+1 < len(models.Content); i += 2 {
		list := child(models.Content[i+1], "loadWith")
		if list == nil || list.Kind != yaml.SequenceNode || slices.Contains(ids, models.Content[i].Value) {
			continue
		}
		flow := list.Style&yaml.FlowStyle != 0
		kept := []string{}
		for _, item := range list.Content {
			if !slices.Contains(ids, item.Value) {
				kept = append(kept, item.Value)
			} else if !flow {
				drop[item.Line] = true
			}
		}
		if !flow || len(kept) == len(list.Content) {
			continue
		}
		line, from := lines[list.Line-1], list.Column-1
		to := strings.Index(line[from:], "]")
		if to < 0 {
			return fmt.Errorf("model %s lists loadWith over several lines; edit it by hand", models.Content[i].Value)
		}
		lines[list.Line-1] = line[:from] + inlineJSON(kept) + line[from+to+1:]
	}
	return nil
}

// forgetLoadWith makes the expected models match what dropFromLoadWith does. A
// list left empty is dropped on both sides: a block list then parses as null
// and a flow list as [].
func forgetLoadWith(want, got map[string]any, ids []string) {
	for id, m := range want {
		model, _ := m.(map[string]any)
		list, _ := model["loadWith"].([]any)
		if len(list) == 0 {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(list), func(v any) bool {
			name, _ := v.(string)
			return slices.Contains(ids, name)
		})
		model["loadWith"] = kept
		after, _ := got[id].(map[string]any)
		if left, _ := after["loadWith"].([]any); len(kept) == 0 && len(left) == 0 {
			delete(after, "loadWith")
			delete(model, "loadWith")
		}
	}
}
