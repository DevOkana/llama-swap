---
title: GPU capacity placement and elastic replicas
summary: Place models within per-GPU memory budgets and configure measured, opportunistic replicas with graceful recovery.
category: guides
tags: [gpu, capacity, placement, replicas, vram, scheduling]
config_keys: [models.*.placement.splitMiB, models.*.placement.contextsInRAM, models.*.placement.savedContextsMiB, routing.router.settings.capacity.placement, routing.router.settings.capacity.placement.checkHostMemory, globalTTL, unloadTimeout, models.*.ttl, models.*.unloadTimeout, models.*.placement.maxReplicas, models.*.placement.replicaMinSavingsSeconds, models.*.placement.replicaQueueThreshold, models.*.placement.replicaTTLSeconds, models.*.placement.replicaProactiveRequests, models.*.placement.replicaProactiveWindowSeconds]
updated: 2027-01-02
---

# GPU capacity placement and elastic replicas

Enable `routing.router.use: capacity` and configure
`routing.router.settings.capacity.placement` to place local processes against
per-GPU budgets. Omitted GPU lists or individual capacities are resolved from
the GPU driver at startup. An explicit `capacityMiB` is an operator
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

On Linux, `checkHostMemory` (off by default, also a switch in the router card)
checks that a model fits in RAM before it is loaded, so a busy machine does not
start to thrash. Free memory is what the system or a visible cgroup v2 limit
leaves; swap never counts. What a model needs is measured while it runs: the
memory it holds plus the code it executes. The first load of each command and
context runs alone, and makes room as for the largest model measured so far. When a model does not fit,
idle and unprotected models are unloaded, oldest first, only as many as needed.
Otherwise it waits up to the queue timeout, and is rejected with `host-memory`
only when it needs more than the machine has. Loaded models keep answering.
A container usually sees its own limit, not what is left on its host.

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
        placement:
          checkHostMemory: true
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
### Open the copy before anyone waits

The rules above need a request in the queue. To open the copy earlier, set both:

```yaml
    placement:
      singleMiB: 18000
      maxReplicas: 2
      replicaProactiveRequests: 5
      replicaProactiveWindowSeconds: 120
      replicaTTLSeconds: 300
```

The copy opens when every slot of the first copy is in use and the model was
given 5 requests in the last 120 seconds. Only inference requests that reached a
backend count. In the web it is the switch "Open it before anyone has to wait"
of the model editor, and the Models page shows the current count.

It needs a server that reports its slots, such as llama-server, and a GPU with a
fresh reading, no model and no work from other programs. It never unloads a
model and waits while anything is queued, loading or being moved. When another
model needs the GPU, the copy takes no new requests, finishes the ones it has
and leaves. If it is still loading, that load finishes first, so the other model
can wait for one load.

Once the copy ends, for any reason, it does not open early again until the same
period has passed and the requests are reached anew. The queue rules keep
working meanwhile. Without `replicaTTLSeconds` or a model `ttl`, an unused copy
stays until another model needs its GPU.

The configuration is refused when only one of the two is set, when `maxReplicas`
is not 2, or when the model is `protected`, since its copy would never leave.
Members of a `loadTogether` group only load into free memory, so a copy that
opened first can keep one out.

Use production timing telemetry to choose the savings margin; no fixed GPU
throughput assumptions are built into the scheduler.

## Models that do not fit on one GPU

`splitMiB` divides one process between GPUs. Its amounts are both the memory
reserved on each GPU and the `--tensor-split` ratio, so they also decide how
many layers each GPU gets:

```yaml
models:
  large:
    cmd: llama-server --port ${PORT} -m /models/large.gguf -c 32768 -np 2
    placement:
      splitMiB:
        GPU-11111111-1111-1111-1111-111111111111: 17000
        GPU-22222222-2222-2222-2222-222222222222: 16200
```

The model manager calculates these amounts from the GGUF file. It adds up the
weights and KV cache of each layer, the buffers of each GPU and the projector on
the first one, and looks for a cut that fits on two cards. It proposes them in
**Settings → Router** for a model that does not fit on any GPU, and when you
register one with **Divide between two GPUs**. It never divides a model, or
lowers its context, on its own.

It gives no amounts, and says why, when the command keeps layers, experts or the
KV cache on the CPU, places tensors by hand, uses a split mode other than
`layer` or loads a draft model. A model with a few layers much larger than the
rest can also be refused: the memory reserved for them would bring more layers
to the same GPU.

Long contexts and large batches (`-ub`) cost more when a model is divided:
llama.cpp keeps four copies of its inputs on each GPU and in host RAM. With a
262,144-token context, a batch of 1024 took 3.4 GiB per GPU and 2.2 GiB of RAM.
Lower `-ub` if it does not fit.

A divided model is one process with one set of slots, and it cannot have a
second copy. It needs room on both GPUs at the same time. Check the real use in
**Models** after the first long request: these amounts are an estimate.

## Supported GPUs

| GPU | State |
| --- | --- |
| NVIDIA | Supported. Tested with two Tesla P40 cards; cards of different sizes are budgeted one by one but have not been tested together. |
| AMD through Vulkan, Linux | Beta. One model runs on one GPU. |
| AMD through ROCm, Intel, other systems | Not supported. |

**NVIDIA.** Capacity, use and health come from `nvidia-smi`, and each
`llama-server` starts with `CUDA_VISIBLE_DEVICES` and `--device CUDA0`.

**AMD through Vulkan (beta).** Capacity, use and the memory of each process come
from the files of the `amdgpu` driver, without extra tools. GPUs are named by PCI
address:

```yaml
routing:
  router:
    use: capacity
    settings:
      capacity:
        placement:
          gpus:
            - uuid: PCI-0000:03:00.0
```

`ls -l /sys/class/drm/card*/device` shows the address. Each `llama-server` starts
with `DRI_PRIME` and `--device Vulkan0`, so it needs a Vulkan build, and Mesa with
its device select layer, which most distributions install with the Vulkan driver.
Limits of the beta:

- `splitMiB` and NVIDIA and AMD GPUs in one configuration are rejected.
- Without the Mesa layer, a system with several GPUs can start a model on the
  wrong one.
- An integrated GPU is budgeted by the memory the firmware reserves for it, not
  by the system memory it can also borrow.
- Stable Diffusion, Whisper and other servers receive `DRI_PRIME` too, which only
  selects the GPU for their Vulkan builds.

What to expect when something is missing:

- **No driver and automatic capacity:** the configuration is rejected with
  `automatic GPU capacity requires a healthy NVIDIA or AMD driver`.
- **No driver and a fixed `capacityMiB`:** the configuration is valid, but no
  model loads. Requests wait and end with a 503 `queue_timeout`, and
  `/api/placement` reports `driver sample failed`. A fixed capacity replaces the
  budget, not the driver.
- **A `llama-server` built for another backend:** it refuses the `--device` and
  does not start, so a model never runs on a GPU that was not planned.
- **`--device` or a variable that selects GPUs, such as `HIP_VISIBLE_DEVICES`,
  `GGML_VK_VISIBLE_DEVICES` or `DRI_PRIME`, in a model with placement:** the
  configuration is rejected.

For other GPUs, use `routing.router.use: group`, or `capacity` with `pools` and
no `placement`, and choose the device in each model's `cmd` or `env`.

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

## Saving contexts to disk

A copy remembers as many conversations as it has slots. When more take turns,
each overwrites another's context, which is then read again from the start.
With two copies, a request goes to the less busy one unless reading the lost
context there would take longer than sharing a GPU. Both times are measured.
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

The model's page says whether its contexts are kept in RAM and on disk, and
**Change** there opens both switches. They are also in the Model Manager, under
Registered, Edit, GPU and memory.

With this setting on, the model's page has a **Conversations** tab. It shows
which conversation each slot holds, which ones are on disk and how large they
are, and how much reading they saved. You can delete one or all of them from
disk. A conversation still in a slot stays there and can be saved again; any
other is read from the start when it continues. Conversations are identified by a code, the
client's User-Agent and their size, never by their text. Clients behind a proxy
such as LiteLLM share its User-Agent.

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
