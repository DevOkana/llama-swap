# Model manager

Implementation notes for the manager. User-facing help is in
`docs/kb/guides/operations/model-manager.md`.

## What it does

- Search Hugging Face, read GGUF headers over HTTP ranges and estimate VRAM
  and RAM from the template's real llama-server flags before downloading.
- Download (resumable, sha256-checked), register a model into `config.yaml`,
  move it between disks and delete it, rewriting the config when the file is
  registered.
- Edit `modelManager` settings, groups, per-model `ttl` and the router
  (`group` / `capacity`) from **Settings**.
- Show local disks with live free space on **Hardware**.

Nothing runs a command the user types: commands come from
`modelManager.templates`, extra flags from `modelManager.allowedFlags`.

## Code map

| Path | Role |
| --- | --- |
| `internal/modelmanager/manager.go` | HTTP routes under `/api/manager/`, auth, status, estimate, download, register |
| `gguf.go`, `estimate.go`, `placement.go` | GGUF header parser and memory estimate following llama.cpp placement rules |
| `fs.go`, `local.go` | local models, delete, move (copy via `.part`, then repoint the config) |
| `configedit.go` | config edits: wait for idle, backup, validate with llama-swap's loader, write, reload, check |
| `register.go`, `settings.go`, `capacity.go` | surgical YAML edits for register, settings, groups / ttl / router |
| `tasks.go` | one task queue; one task per local file at a time |
| `system.go` | detected VRAM/RAM limits |
| `internal/hw/storage_*.go` | local disk detection shared by Hardware and the manager |
| `ui/src/lib/manager*.ts` | pure logic (tested with vitest) |
| `ui/src/components/manager/` | Svelte components, one concern each |

Configuration edits validate the candidate, require the server to be idle,
write a `.bak-manager-<time>` copy and replace the file atomically before
requesting a reload. Queue tasks can wait for idleness before committing;
`changeConfig` rechecks it and rejects a conflicting edit.
Edits replace only the lines they own; a DeepEqual of the rest of the
document guards against collateral changes.

## API

All routes need `X-Manager-Key` (one of `modelManager.apiKeys`) and refuse
cross-site requests. Writes that change the config return a task (202).

`GET /status`, `/search`, `/repo`, `/estimate`, `/local`, `/settings`,
`/routing`, `/tasks` · `POST /download`, `/register/preview`,
`/register/apply`, `/local/move`, `/local/delete`, `/settings`, `/routing`,
`/tasks/<id>/cancel`.

## Tests

- Go: `go test ./internal/modelmanager/ ./internal/hw/ ./internal/server/`
  (`TestModelManager_*`). They cover placement rules, hybrid and
  sliding-window KV, YAML edits keeping comments and the rest of the file,
  path traversal, auth, download resume, move and delete of registered
  models, one task per file, settings and routing saves with reload.
- UI: `cd ui && npx vitest run` and `npx svelte-check` (Node 24).

## Known gaps

- Compute buffers are a fixed 1 GiB allowance; long contexts with a large
  `-ub` need a few percent more than estimated.
- Gathers CUDA cannot run. Qwen4-35B-A3B keeps `per_layer_token_embd`
  (10.73 GiB, IQ4_NL, rows of 128 values) in the input layer. ggml-cuda only
  gathers IQ4_NL/MXFP4 rows that are a multiple of 256 values, so even with
  `-ot per_layer_token_embd=CUDA0` llama.cpp holds a copy in pinned host
  memory. The first estimate missed it (about 1 GiB of RAM) and loading it on
  the P40 ran the 10 GiB container, then the host, out of memory. The
  estimate now adds that copy to RAM (`cudaGathers`); other backends and
  other unsupported ops are not modelled.
- Placement starts with declared `singleMiB` or `splitMiB` and can learn a
  higher single-GPU process measurement per effective signature and GPU.
  Driver readings and container PID namespaces can limit attribution; do not
  treat the estimate as exact.
