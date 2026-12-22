package config

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mostlygeek/llama-swap/internal/childenv"
	"gopkg.in/yaml.v3"
)

// Use safe scalar text for the provenance pass so unquoted flow-style env
// references can be parsed without looking at the values of the variables.
var envReferenceMarker = regexp.MustCompile(`__llama_swap_env_ref_([a-zA-Z_][a-zA-Z0-9_]*)~`)
var shellEnvReference = regexp.MustCompile(`\$([a-zA-Z_][a-zA-Z0-9_]*)|\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)

type envSource struct {
	raw          map[string]any
	declarations configMacroConfig
}

func readEnvSource(text string) envSource {
	marked := envMacroRegex.ReplaceAllString(text, "__llama_swap_env_ref_${1}~")
	var source envSource
	// The ordinary loader reports malformed YAML and macro declarations.
	if yaml.Unmarshal([]byte(marked), &source.raw) != nil || yaml.Unmarshal([]byte(marked), &source.declarations) != nil {
		return envSource{}
	}
	return source
}

func envReferences(value any, names map[string]bool, shell bool) {
	switch v := value.(type) {
	case string:
		for _, match := range envReferenceMarker.FindAllStringSubmatch(v, -1) {
			names[match[1]] = true
		}
		if shell {
			for _, match := range shellEnvReference.FindAllStringSubmatch(v, -1) {
				name := match[1]
				if name == "" {
					name = match[2]
				}
				names[name] = true
			}
		}
	case []any:
		for _, item := range v {
			envReferences(item, names, shell)
		}
	case map[string]any:
		for _, item := range v {
			envReferences(item, names, shell)
		}
	}
}

func envField(value any, path ...string) any {
	for _, field := range path {
		m, _ := value.(map[string]any)
		value = m[field]
	}
	return value
}

func sortedEnvNames(names map[string]bool) []string {
	var result []string
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

func (c *Config) setChildCredentials(sources []envSource) {
	var globals MacroList
	for _, source := range sources {
		globals = append(globals, source.declarations.Macros...)
	}
	credentials := map[string]bool{}
	allowed := map[string]map[string]bool{}
	for _, source := range sources {
		for _, field := range [][]string{{"apiKeys"}, {"modelManager", "apiKeys"}, {"ui", "session", "secret"}} {
			envReferences(substituteMacroList(envField(source.raw, field...), globals), credentials, false)
		}
		hooks, _ := source.raw["auth"].([]any)
		for _, hook := range hooks {
			envReferences(substituteMacroList(envField(hook, "settings", "keys"), globals), credentials, false)
		}
		peers, _ := source.raw["peers"].(map[string]any)
		for _, peer := range peers {
			for _, field := range []string{"apiKey", "tailcatKey"} {
				envReferences(substituteMacroList(envField(peer, field), globals), credentials, false)
			}
			// A Tailcat peer URL embeds its connection credential.
			if proxy, ok := substituteMacroList(envField(peer, "proxy"), globals).(string); ok && strings.HasPrefix(proxy, "tailcat://") {
				envReferences(proxy, credentials, false)
			}
		}
		models, _ := source.raw["models"].(map[string]any)
		for id, model := range models {
			names := allowed[id]
			if names == nil {
				names = map[string]bool{}
				allowed[id] = names
			}
			macros := mergeModelMacros(id, globals, source.declarations.Models[id].Macros)
			for _, field := range []string{"cmd", "cmdStop", "env"} {
				value := envField(model, field)
				if field == "cmd" || field == "cmdStop" {
					if cmd, ok := value.(string); ok {
						value = StripComments(cmd)
					}
				}
				envReferences(substituteMacroList(value, macros), names, true)
			}
		}
	}
	c.childCredentials = sortedEnvNames(credentials)
	for id, model := range c.Models {
		model.childCredentials = c.childCredentials
		model.allowedEnv = sortedEnvNames(allowed[id])
		c.Models[id] = model
	}
}

// ChildCredentials returns the environment names used for llama-swap credentials.
func (c Config) ChildCredentials() []string { return slices.Clone(c.childCredentials) }

// ChildEnvironment filters only inherited values. Explicit model env entries
// are applied by the process launcher after this step.
func (m ModelConfig) ChildEnvironment(inherited []string) []string {
	return childenv.Filter(inherited, m.childCredentials, m.allowedEnv)
}
