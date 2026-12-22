package config

import (
	"os"
	"slices"
	"testing"
)

func TestConfig_ChildCredentialsAcrossSourcesAndReload(t *testing.T) {
	for _, name := range []string{"API_CREDENTIAL", "MANAGER_CREDENTIAL", "PEER_CREDENTIAL", "HF_TOKEN", "OTHER_SETTING"} {
		t.Setenv(name, "fixture")
	}
	dir := t.TempDir()
	path := writeYAML(t, t.TempDir(), "config.yaml", `macros:
  manager: ${env.MANAGER_CREDENTIAL}
  useManager: ${manager}
auth:
  - use: apiKeys
    settings:
      keys: [${env.API_CREDENTIAL}]
modelManager:
  apiKeys: ['${useManager}']
peers:
  remote:
    proxy: http://example.invalid
    apiKey: ${env.PEER_CREDENTIAL}
    models: [remote-model]
`)
	writeYAML(t, dir, "models.yaml", `models:
  ordinary:
    cmd: echo hello
    proxy: http://localhost:9000
  shared:
    cmd: echo ${useManager}
    proxy: http://localhost:9001
  env-model:
    cmd: echo hello
    proxy: http://localhost:9002
    env: ['BACKEND_KEY=${env.PEER_CREDENTIAL}', 'HF_TOKEN=${env.HF_TOKEN}']
`)
	cfg, err := LoadConfigSources(path, dir)
	if err != nil {
		t.Fatal("load failed")
	}
	check := func(cfg Config, model string, blocked ...string) {
		t.Helper()
		names := []string{"API_CREDENTIAL", "MANAGER_CREDENTIAL", "PEER_CREDENTIAL", "HF_TOKEN", "OTHER_SETTING", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY"}
		var env []string
		for _, name := range names {
			env = append(env, name+"=fixture")
		}
		got := cfg.Models[model].ChildEnvironment(env)
		for _, name := range names {
			if slices.Contains(got, name+"=fixture") == slices.Contains(blocked, name) {
				t.Errorf("unexpected inheritance for %s in %s", name, model)
			}
		}
	}
	check(cfg, "ordinary", "API_CREDENTIAL", "MANAGER_CREDENTIAL", "PEER_CREDENTIAL", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY")
	check(cfg, "shared", "API_CREDENTIAL", "PEER_CREDENTIAL", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY")
	check(cfg, "env-model", "API_CREDENTIAL", "MANAGER_CREDENTIAL", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY")
	if err := os.WriteFile(path, []byte(`macros:
  manager: ${env.MANAGER_CREDENTIAL}
  useManager: ${manager}
apiKeys: [${env.API_CREDENTIAL}]
`), 0600); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadConfigSources(path, dir)
	if err != nil {
		t.Fatal("reload failed")
	}
	check(reloaded, "ordinary", "API_CREDENTIAL", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY")
	check(cfg, "ordinary", "API_CREDENTIAL", "MANAGER_CREDENTIAL", "PEER_CREDENTIAL", "LLAMA_SWAP_UI_SECRET", "LLAMA_SWAP_API_KEY")
}
