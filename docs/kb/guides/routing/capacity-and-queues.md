---
title: Routing capacity and request queues
summary: Configure concurrencyLimit and globalConcurrencyLimit, and understand queued work while a model is loading or busy.
category: guides
tags: [routing, queue, capacity, concurrency, concurrency-limit, max-concurrent-requests, global-concurrency-limit, rate-limit]
config_keys: [routing, models.*.concurrencyLimit, globalConcurrencyLimit, models.*.compat.ignoreWebsockets, upstream.ignorePaths]
updated: 2026-12-21
---

# Routing capacity and request queues

There is no `models.*.maxConcurrentRequests` setting. The real per-model key
is `models.*.concurrencyLimit`, which limits active parallel requests.

The router queues requests when a selected model cannot yet serve. With GPU
capacity placement, ready compatible instances can serve while new loads wait
for a valid GPU budget. FIFO `serialLoads: true` serializes placement loads
above 2 GiB when a load is already active; smaller placement loads may proceed.
`queueTimeoutSeconds` defaults to 120 seconds and `maxQueuedRequestsPerModel`
to 10. With GPU placement a model admits `concurrencyLimit` times two when
`maxReplicas` allows a replica (once otherwise), plus `maxQueuedRequestsPerModel` requests; further requests get
HTTP 429. Only the backend slots run at once, so more requests than
`maxQueuedRequestsPerModel` can be waiting: with `concurrencyLimit: 10`, a
replica allowed, two slots per copy and 10 queued, 30 are admitted, 4 run and 26 wait.
Lower `concurrencyLimit` to bound the wait. Avoid using many simultaneous client retries as a capacity control:
they create more queued work. Choose a routing policy that fits the models that
may coexist, then set client timeouts high enough for the queue and load time.

Inspect the Activity view and logs when latency grows. A queue that never drains
can indicate a command, proxy, health check, unavailable GPU or insufficient
capacity; see
`guides/model-runtime/troubleshooting-model-wont-load`.

## Global concurrency limit

`globalConcurrencyLimit` is a top-level setting, separate from
`models.*.concurrencyLimit`. It caps the number of inference requests served
at once across every model combined, using a single shared semaphore:

```yaml
globalConcurrencyLimit: 8
```

The default is `0`, meaning no limit — the semaphore is not even added to the
request chain, so a default config pays no cost for the feature. Once the
limit is reached, further requests are rejected immediately with an HTTP 429
response rather than queued; there is no wait for a slot to free up. Clients
should treat a 429 as a signal to back off and retry, the same way they handle
a per-model concurrency limit rejection.

Use this to protect shared hardware (CPU, disk, network) from being
overwhelmed by traffic spread across many different models, which a per-model
`concurrencyLimit` cannot do since it only counts requests to one model at a
time.

Both limits count a websocket, such as a `/v1/realtime` session, as one request
for as long as it stays open; see `guides/api-integration/v1-realtime`.

Requests through `/upstream/<model>/...` take a global slot too, custom
endpoints included. Two kinds take none, as neither can start a model: a GET
or HEAD for a path matching `upstream.ignorePaths`, such as a static file of
the model's own web UI, and a websocket whose model sets
`compat.ignoreWebsockets`. The UI's page itself, and any POST, still take a
slot.

## Physical slots with GPU placement

For GPU placement, `concurrencyLimit` remains an administrative limit. Each
instance also has a physical execution capacity. When llama-server reports a
positive `total_slots` in `/props`, that value takes precedence; otherwise the
last explicit positive `-np` or `--parallel` value, or
`LLAMA_ARG_N_PARALLEL` when no flag is given, is used. The result is limited
by `concurrencyLimit`. For a directly launched llama-server with no known
parallel value, placement conservatively allows one request per instance.
A request asking for several outputs (`n` greater than one) counts as one
request here, but llama-server runs each output in its own slot, so it can
briefly hold more tasks than slots; the extra ones wait inside llama-server.
Other backends retain their existing concurrency limit. Excess
requests wait in the proxy subject to the configured queue and timeout.
