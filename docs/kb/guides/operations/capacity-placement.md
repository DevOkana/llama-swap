---
title: GPU capacity placement and elastic replicas
summary: Place models within per-GPU memory budgets and configure measured, opportunistic replicas with graceful recovery.
category: guides
tags: [gpu, capacity, placement, replicas, vram, scheduling]
config_keys: [models.*.placement.contextsInRAM, models.*.placement.savedContextsMiB, routing.router.settings.capacity.placement, globalTTL, unloadTimeout, models.*.ttl, models.*.unloadTimeout, models.*.placement.maxReplicas, models.*.placement.replicaMinSavingsSeconds, models.*.placement.replicaQueueThreshold, models.*.placement.replicaTTLSeconds]
updated: 2026-12-30
---

# GPU capacity placement and elastic replicas

Enable `routing.router.use: capacity` and configure
`routing.router.settings.capacity.placement` to place local processes against
per-GPU budgets. Omitted GPU lists or individual capacities are resolved from
NVIDIA driver detection at startup. An explicit `capacityMiB` is an operator
budget; `marginMiB` and external usage reduce the space available for new
loads. A device error or a stale reading blocks new loads on the affected GPU.
When `nvidia-smi` is only slow, the last good reading is used for up to 27
seconds, about three failed queries.
GPU inventory tracks suspect and offline devices. A ready compatible instance
with a free slot can serve without another memory reservation, subject to
request compatibility. Only a GPU the inventory reports offline stops a ready
instance from serving; a suspect GPU or a failed, stale or missing driver
sample blocks new loads and replicas there but not a ready instance. A probe
in which every GPU returns an error keeps them suspect instead of offline and
does not count toward taking any one card offline, because it cannot tell a
lost card from a broken monitor; a backend that really lost its GPU fails on
its own. A probe that only runs out of time changes nothing. An offline GPU
needs three good probes in a row to come back.

Each model declares `singleMiB` or a `splitMiB` vector. Driver process memory
can raise a learned demand for the same GPU and effective process signature.
Container PID namespaces can make attribution approximate, so validate memory
on the target system. Capacity placement accounts for each model's per-GPU
memory vector before starting a process. `maxReplicas: 0` or `1` preserves single-instance behavior;
`2` opts a model into one opportunistic single-GPU copy on another empty GPU.
Replicas do not use tensor splitting and do not evict other models to start.

The scheduler reuses a compatible READY instance with a free slot, choosing
between available copies using observed service time and activity. When the
primary is saturated and a second copy is eligible, it compares observed load and service durations: estimated primary queue
ETA versus replica load plus service ETA. It starts the copy when the
estimated saving is greater than `replicaMinSavingsSeconds` or the queue
threshold is reached. It gathers these
durations from completed scheduler loads and requests. Until both samples are
available, it waits by default. A positive `replicaQueueThreshold` permits
a copy as soon as that many requests are waiting for the logical model,
including aliases and `setParamsByID` names. Active and cancelled requests
are excluded. Below the threshold the measured ETA policy applies. Zero
disables the queue override. An omitted or `auto` threshold now uses measured ETA savings alone once load and service timings are available.
Before both timings are measured, detected primary slots from `/props` serve
as the queue threshold. If neither source is available, the copy waits.
The editor shows the smallest waiting queue that would permit a copy with a
full primary, or indicates that a copy is not worthwhile at current speeds. Automatic minimum saving accepts any
positive measured saving, including load time in the ETA.
Service durations are measured per completed inference request. The model's
`ttl` controls idle unloading for both primary and replica instances unless a
positive `replicaTTLSeconds` overrides the replica. An omitted model `ttl`
inherits `globalTTL`; `unloadTimeout` sets the graceful stop limit and defaults
to the global `unloadTimeout`.

The second GPU must have enough effective capacity and contain no other model,
reservation, claim, or queued demand for another model. A replica already
serving requests can enter DRAINING when a feasible request for another model
needs its memory. New requests use the primary or queue; active requests finish
before the process is stopped and its exit is confirmed. An impossible request
does not drain a replica, and protected models remain protected.

`replicaTTLSeconds` optionally overrides the model's idle TTL for the secondary
copy. If unset, `auto` or zero, the replica inherits the model TTL. TTL unloads never
stop an active inference. A failed replica load is settled once. Callers return
to the primary queue only after the failed replica's stop is confirmed and the
request remains eligible for retry. If process exit is unconfirmed, its memory
remains accounted and callers receive an error instead of returning to the
queue. If the primary disappears, a compatible ready copy serves as an ordinary
model instance: it remains eligible for normal LRU
eviction (unless the model is protected) and uses the model TTL by default.

Example:

```yaml
routing:
  router:
    use: capacity
    settings:
      capacity:
        placement: {}
models:
  large:
    cmd: llama-server --model /models/large.gguf --port ${PORT}
    concurrencyLimit: 1
    placement:
      singleMiB: 18000
      maxReplicas: 2
      replicaMinSavingsSeconds: 2
      replicaQueueThreshold: 4
      replicaTTLSeconds: 300
```

With four waiting requests and an eligible second GPU, the scheduler starts
a copy even if measured savings are small. Placement status exposes
`reasonCode` on the replica (`replica-queue-threshold` or `replica-eta-savings`)
and waiting requests (`replica-no-empty-gpu`, `replica-below-threshold` or
`replica-insufficient-savings`). The idle TTL keeps the copy available for
subsequent bursts.
Use production timing telemetry to choose the savings margin; no fixed GPU
throughput assumptions are built into the scheduler.

## Queues and loading

`queueTimeoutSeconds` bounds placement waiting; omitted or zero uses 120
seconds. `maxQueuedRequestsPerModel` defaults to 10. `evictionPolicy` is `lru`
by default or `demand`; both protect active and explicitly protected models.
With FIFO `serialLoads: true`, a placement load above 2 GiB waits for an
existing active load; loads of 2 GiB or less can proceed.

## Manual routing controls

Capacity placement can store a per-model `placement.policy` with mode `auto`,
`prefer`, `force`, or `split` and stable GPU UUIDs. Runtime operator controls,
request overrides, queue reassignment and safe move confirmation are documented
in [the placement API contract](../../../development/placement-api.md). Changing
a policy does not move a resident; use the separate preview and confirmed move
action when a running model must be reloaded onto the selected devices.
Per-request context changes use `X-Llama-Swap-Context-Tokens` and a positive
`placement.maxContextTokens`; they require a credential with a matching
`allowHeaderFlag: context-tokens` grant.

## Host RAM of a model on the GPU

A small model can use more host RAM than a large one. With flash attention,
llama-server reserves a buffer to pass the attention mask to the GPU, and its
size does not depend on the model:

```
context of one slot x --ubatch-size x 2 bytes
```

A 4B model with 262,144 tokens of context measured:

| `--ubatch-size` | Context | Buffer | Prompt speed |
| --- | --- | --- | --- |
| 1024 | 262,144 | 544 MB | 1173 tokens/s |
| 512 | 262,144 | 278 MB | 1133 tokens/s |
| 256 | 262,144 | 145 MB | 1098 tokens/s |
| 512 | 131,072 | 150 MB | 1136 tokens/s |

Lower `--ubatch-size` first, then a context larger than your conversations need,
which also frees GPU memory. `--batch-size` made no difference. Embedding models
need an ubatch as large as their longest input.

Tensors left on the CPU add to this. To move the token table to the GPU, add
`-ot ^token_embd[.]weight$=CUDA0` and check that the model still fits.

`contextsInRAM` only reaches commands that start llama-server directly. When a
wrapper script starts it, set `LLAMA_ARG_CACHE_RAM=0` and
`LLAMA_ARG_CTX_CHECKPOINTS=1` in the model's `env`.

## Saving contexts to disk

A copy remembers as many conversations as it has slots. When more take turns,
each overwrites another's context, which is then read again from the start.
For placed llama-server processes, `placement.contextsInRAM` overrides command
flags and environment variables at launch. The saved command stays unchanged.

| Switch | What llama-swap starts |
| --- | --- |
| Off (default) | Removes RAM cache, checkpoint, idle-slot and disk cache options. Sets `LLAMA_ARG_CACHE_RAM=0` and `LLAMA_ARG_CTX_CHECKPOINTS=1`. |
| On | Removes RAM cache size 0, checkpoint counts 0 or 1 and disabled idle-slot caching. Keeps other sizes and sets no defaults. |

Disk prompt caching requires the RAM cache. One checkpoint lets hybrid models
continue a conversation without rereading the whole prompt. Builds that ignore
these variables may still use several GB of RAM even with full GPU offload.
Continuing a conversation costs the same either way. Going back to a point
before the last checkpoint reads the whole prompt again when this is off. On one
4B hybrid model each checkpoint took 50 MB, so the 32 llama-server allows per
slot reached 1.6 GB.

`placement.savedContextsMiB` saves a context before it is overwritten and
restores it when its conversation returns. It is off by default:

```yaml
models:
  chat:
    cmd: llama-server --port ${PORT} -m /models/chat.gguf
    placement:
      singleMiB: 22000
      contextsInRAM: false
      savedContextsMiB: 20480 # disk space these files may use
```

The model editor of the UI has the same switch, under **GPU and memory**. The
files go to a directory next to `store.path` (`llama-swap.db` uses
`llama-swap_contexts`), which llama-swap creates and passes to llama-server. To
use another disk, put `--slot-save-path` with an existing directory in `cmd`.

Only conversations that came back at least once are saved, and only when saving
and restoring takes less time than reading again. Both are measured on your
hardware. When the limit is reached, the oldest file is deleted.

What goes wrong:

- `savedContextsMiB` with neither `store.path` nor `--slot-save-path`, or with a
  `--slot-save-path` that does not exist, fails to start.
- The files hold the conversations' contents. Keep the directory private to the
  user that runs llama-swap.
- Contexts are large, about 1 GB for 67,000 tokens on one tested model, and
  every save writes that much to the disk. Mind the wear of consumer SSDs.
- llama-server stops generating while it writes, so other conversations on that
  copy pause: 14 to 21 seconds for 129,000 tokens on the same model.
- Files are deleted at shutdown and at startup. They do not survive a restart.
