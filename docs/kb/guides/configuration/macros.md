---
title: Reusing configuration with macros
summary: Global and per-model macros, environment variable macros, and the ordering rules that trip people up.
category: guides
tags: [macros, env, dry, substitution]
config_keys: [macros, models.*.macros]
updated: 2026-12-13
---

# Reusing configuration with macros

Macros are string substitutions that keep long `cmd` lines from repeating
themselves.

```yaml
macros:
  "latest-llama": >
    /path/to/llama-server --port ${PORT}
  "default_ctx": 4096
  "default_args": "--ctx-size ${default_ctx}"

models:
  model1:
    cmd: |
      ${latest-llama}
      -m /models/a.gguf
      ${default_args}
  model2:
    cmd: |
      ${latest-llama}
      -m /models/b.gguf
      ${default_args}
```

## Two scopes

**Global** macros, under the top-level `macros:` key, can be used in any
configuration value.

**Model** macros, under a model's own `macros:` key, are scoped to that model
and **override** a global macro of the same name:

```yaml
macros:
  default_ctx: 4096

models:
  big-context:
    macros:
      default_ctx: 32768      # wins for this model only
    cmd: llama-server --port ${PORT} -m /models/a.gguf --ctx-size ${default_ctx}
```

## The rules that bite

- **Names**: under 64 characters, matching `^[a-zA-Z0-9_-]+$`. Not `PID`,
  `PORT` or `MODEL_ID` — those are reserved.
- **Values** may be strings, numbers or booleans.
- **Macros may reference other macros, but only ones defined before them.** A
  macro referring to a later definition does not resolve. This is the most
  common macro bug — reorder the definitions.
- In GPU placement, slots shown for a model use the last `-np` or
  `--parallel` value in the expanded command; a model can override a flag
  supplied earlier by a macro.

Global macros count as defined before every model macro, so an override can use
the other globals, whatever their order. A macro that only the model defines
must still come before the macros that use it:

```yaml
macros:
  default_args: "--ctx-size 4096"
  kv_cache: "--cache-type-k q8_0"

models:
  big-context:
    macros:
      ctx: "--ctx-size 32768"
      default_args: "${ctx} ${kv_cache}"      # replaces the global default_args
    cmd: llama-server --port ${PORT} -m /models/a.gguf ${default_args}
```

With `ctx` below `default_args`, config loading fails with
`unknown macro '${ctx}'`.

## Types are preserved

A value that is *exactly* one macro keeps its type. A macro interpolated into a
larger string becomes a string:

```yaml
macros:
  temp: 0.7

models:
  m1:
    metadata:
      temperature: ${temp}                    # the number 0.7
      note: "running at temp=${temp}"         # the string "running at temp=0.7"
```

This matters for `metadata` and `filters.setParams`, where a stringified number
may not be what the upstream expects.

Quote model IDs that YAML reads as numbers or booleans. For example, use
`"007":` under `models` and `members: ["007"]` in a group. This keeps both
leading zeros in `${MODEL_ID}`.

## Environment variable macros

`${env.VAR_NAME}` reads from the process environment:

```yaml
macros:
  model_dir: "${env.MODEL_DIR}"

apiKeys:
  - "${env.LLAMA_SWAP_KEY}"
```

Two things to know:

- Env macros are substituted **first**, before regular macros.
- **If the variable is not set, config loading fails with an error.** That is
  deliberate — it fails loudly at startup rather than silently starting with an
  empty API key.

This is the recommended way to keep secrets out of a config file you want to
commit. See `guides/api-integration/api-keys-and-auth`.

### Environment inherited by model commands

llama-swap removes `LLAMA_SWAP_UI_SECRET`, `LLAMA_SWAP_API_KEY`, and variables
referenced by its own API keys, manager keys, authentication keys, UI session
secret and peer credentials from the environment inherited by child processes.
The credential names are recalculated when configuration is reloaded.
Ordinary variables such as `HF_TOKEN` are still inherited unless they also
supply a llama-swap credential.

A model can explicitly request a variable in its `cmd`, `cmdStop` or `env`.
For example, to share a key with a backend that needs it:

```yaml
apiKeys: ["${env.SHARED_KEY}"]
models:
  backend:
    cmd: llama-server --port ${PORT} -m /models/a.gguf
    env:
      - "SHARED_KEY=${env.SHARED_KEY}"
```

The explicit model environment takes precedence over inherited values.
The same environment is used for the start and stop commands, including
when GPU placement is active.

## Macros work almost everywhere

Not just `cmd` — `cmdStop`, `proxy`, `checkEndpoint`, `metadata`, `filters`,
`apiKeys` and peer settings all accept macros. Inside `metadata` they even
substitute into nested lists and objects.

## Related

- `reference/config/macros` — the annotated reference
- `guides/model-runtime/writing-cmd` — where macros usually go
