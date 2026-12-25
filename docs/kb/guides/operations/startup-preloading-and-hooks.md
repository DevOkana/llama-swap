---
title: Startup preloading and hooks
summary: Load selected models at startup or together with another model, and run hooks around lifecycle events.
category: guides
tags: [startup, preload, hooks, operations, load together, companions]
config_keys: [hooks, models.*.ttl, models.*.loadWith]
updated: 2026-12-25
---

# Startup preloading and hooks

Use startup hooks when an external action must run as llama-swap starts, and
preload only models your machine can keep resident. A model with `ttl: 0` stays
loaded after it has been requested; preloading does not make an incompatible
model fit in memory. `hooks.on_startup.preload` takes model IDs or aliases, not
group names; an unknown name fails the configuration load.

```yaml
models:
  llama-8b:
    cmd: llama-server --port ${PORT} -m /models/llama-8b.gguf
    aliases:
      - llama

hooks:
  on_startup:
    preload:
      - llama # an alias of llama-8b; the ID llama-8b works too
```

Keep hook commands fast and observable. A failing hook or a model that cannot
become healthy should be diagnosed in logs before adding retries.

## Load models together

`loadWith` loads other models once a model becomes ready, so the first request
to each of them does not wait. It takes model IDs or aliases; an unknown name
fails the configuration load.

```yaml
models:
  assistant:
    cmd: llama-server --port ${PORT} -m /models/assistant.gguf
    loadWith: [whisper, tts]
  whisper:
    cmd: whisper-server --port ${PORT} -m /models/whisper.bin
    ttl: 600
  tts:
    cmd: tts-server --port ${PORT}
    ttl: 600
```

The requested model answers first. The others then load one at a time, and only
if they fit in free memory: they never unload a model, never go ahead of a
waiting request and never wait for memory. One that does not fit is skipped, the
log says so, and it loads on its first request as usual.

- It works one way. For `whisper` to bring `assistant` too, list it there. To
  make a group, list the main model on each of the others: loading any of them
  loads the main model, which then loads the rest. If the main model does not
  fit, the rest do not load either.
- It happens when the model loads. A companion that unloads later, by `ttl` or
  by hand, comes back on its next request or the next time the model loads.
- Each router decides what fits. The `capacity` router counts memory. With the
  `group` router, put the models in a group with `swap: false`; the default
  group runs one model at a time, so nothing would load.
- A companion uses memory that a second copy of a model could need. Leave
  `loadWith` empty on models that use `maxReplicas: 2` if the copy matters more.

In the web interface, edit the model and use **Load together**. **Work as a
group** also adds this model to the lists of the ones you pick. The model list
says when a companion did not fit.
