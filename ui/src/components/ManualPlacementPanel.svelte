<script lang="ts">
  import { stateLabel } from "$lib/i18n/states.js";
  import { t } from "$lib/i18n/index.svelte.js";
  import { onMount } from "svelte";
  import { fetchPerformance } from "../stores/api";
  import { Button } from "$lib/components/ui/button";
  import {
    applyPlacementMove,
    cancelPlacementMove,
    fetchManualPlacement,
    placementRevision,
    placementStatus,
    previewPlacementMove,
    reassignPlacementRequest,
    putPlacementPolicy,
    PlacementAPIError,
  } from "../stores/manualPlacement";
  import type { ManualModelPlacement, ManualPlacementStatus } from "../lib/types";

  interface MoveImpact {
    planAction?: unknown;
    planReason?: unknown;
    planDetail?: unknown;
    activeRequests?: unknown;
    victims?: unknown;
    claimBlocked?: unknown;
  }

  let { view }: { view: "hardware" | "models" } = $props();
  let status = $derived<ManualPlacementStatus | null>($placementStatus);
  let loading = $state(true);
  let error = $state("");
  let unavailable = $state(false);
  let busy = $state("");
  let impacts = $state<Record<string, MoveImpact>>({});
  let impactTargets = $state<Record<string, string[]>>({});
  let requestTargets = $state<Record<string, string>>({});
  let policySelections = $state<Record<string, string>>({});
  let showAllPolicies = $state(false);
  let gpuReadouts = $state<Record<string, { name: string; temperature?: number }>>({});
  let epoch = 0;

  const gib = (value: number | null | undefined) => value == null
    ? t("manualplacementpanel.unknown")
    : `${(value / 1024 ** 3).toFixed(2)} GiB`;
  const shortGPU = (uuid: string) => uuid.length > 14 ? `${uuid.slice(0, 8)}…${uuid.slice(-4)}` : uuid;
  const gpuLabel = (uuid: string) => {
    const index = status?.gpus.findIndex((gpu) => gpu.uuid === uuid) ?? -1;
    return index < 0 ? shortGPU(uuid) : `GPU ${index} · ${shortGPU(uuid)}`;
  };
  const instanceState = (instance: { draining: boolean; state: string; active: number }) =>
    instance.draining ? t("manualplacementpanel.draining") : instance.state === "loading" ? t("manualplacementpanel.loading") : instance.active > 0 ? t("manualplacementpanel.active_alt") : stateLabel(instance.state).toUpperCase();
  let activeRequests = $derived(status?.requests.filter((request) => request.state === "active" || request.state === "pending") ?? []);
  let visiblePolicies = $derived((status?.models ?? []).filter((model) => showAllPolicies || status?.instances.some((instance) => instance.model === model.model)));
  const waitTexts: Record<string, string> = $derived({
    "compatible-saturated": t("manualplacementpanel.waiting_for_a_free_slot_on_a_running_copy_of_the_model"),
    "replica-below-threshold": t("manualplacementpanel.waiting_for_more_queued_requests_to_reach_the_replica_threshold"),
    "replica-insufficient-savings": t("manualplacementpanel.waiting_because_the_estimated_time_savings_are_too_small_to_start_a_second_"),
    "replica-no-empty-gpu": t("manualplacementpanel.waiting_for_an_empty_eligible_gpu_for_a_second_copy"),
    "replica-queue-threshold": t("manualplacementpanel.the_queue_threshold_permits_a_second_copy"),
    "replica-eta-savings": t("manualplacementpanel.estimated_time_savings_permit_a_second_copy"),
    "compatible-committed": t("manualplacementpanel.waiting_for_the_selected_model_to_finish_loading"),
    "compatible-loading": t("manualplacementpanel.waiting_for_the_selected_model_to_finish_loading"),
    "external-pressure": t("manualplacementpanel.waiting_for_gpu_memory_held_by_other_processes"),
    "reservation-pressure": t("manualplacementpanel.waiting_for_gpu_memory_reserved_by_another_load"),
    "temporary-capacity": t("manualplacementpanel.waiting_for_gpu_capacity_a_gpu_may_be_busy_or_being_checked"),
    "gpu-offline": t("manualplacementpanel.waiting_for_an_unavailable_gpu_to_recover"),
    "context-mismatch": t("manualplacementpanel.waiting_for_an_instance_with_the_requested_context"),
    "retained-by-demand": t("manualplacementpanel.waiting_while_another_model_with_queued_requests_keeps_its_gpu"),
  });
  const requestExplanation = (request: { reason?: string; reasonCode?: string }) =>
    (request.reasonCode && waitTexts[request.reasonCode]) || request.reason || t("manualplacementpanel.waiting_for_a_gpu_placement_decision");

  async function load() {
    const request = ++epoch;
    loading = status === null;
    try {
      const next = await fetchManualPlacement();
      if (request !== epoch) return;
      unavailable = next === null;
      policySelections = Object.fromEntries((next?.models ?? []).map((model) => [model.model, policyValue(model)]));
      for (const [model, target] of Object.entries(impactTargets)) {
        const current = next?.models.find((entry) => entry.model === model);
        if (!current || current.mode === "auto" || current.gpus.join(",") !== target.join(",")) {
          delete impacts[model];
          delete impactTargets[model];
        }
      }
      impacts = impacts;
      impactTargets = impactTargets;
      error = "";
    } catch (cause) {
      if (request !== epoch) return;
      const statusCode = cause instanceof PlacementAPIError ? cause.status : 0;
      unavailable = false;
      error = statusCode === 403
        ? t("manualplacementpanel.operator_access_required")
        : cause instanceof Error ? cause.message : t("manualplacementpanel.unable_to_read_placement_status");
    } finally {
      if (request === epoch) loading = false;
    }
  }

  async function refreshAfterError(cause: unknown, fallback: string) {
    const message = cause instanceof Error ? cause.message : fallback;
    await load();
    error = message;
  }

  onMount(() => {
    let active = true;
    let firstRevision = true;
    const unsubscribe = placementRevision.subscribe(() => {
      if (firstRevision) { firstRevision = false; return; }
      if (active) void load();
    });
    void load();
    let perfActive = true;
    const loadPerf = async () => {
      const perf = await fetchPerformance();
      if (!perfActive || !perf?.enabled) return;
      const next: Record<string, { name: string; temperature?: number }> = {};
      for (const device of perf.devices.filter((item) => item.kind === "gpu")) {
        const series = perf.series.find((item) => item.device === device.id && item.metric === "gpu.temp");
        next[device.uuid ?? device.id] = { name: device.name, temperature: series?.v.length ? series.v[series.v.length - 1] : undefined };
      }
      gpuReadouts = next;
    };
    if (view === "models") void loadPerf();
    const perfTimer = view === "models" ? setInterval(() => { if (document.visibilityState === "visible") void loadPerf(); }, 5000) : undefined;
    const timer = setInterval(() => { if (document.visibilityState === "visible") void load(); }, 5000);
    return () => { active = false; perfActive = false; unsubscribe(); clearInterval(timer); if (perfTimer) clearInterval(perfTimer); epoch++; };
  });

  function policyValue(policy: ManualModelPlacement): string {
    if (policy.mode === "auto") return "auto";
    return `${policy.mode}|${policy.gpus.join(",")}`;
  }

  async function changePolicy(model: ManualModelPlacement, value: string) {
    const [mode, raw = ""] = value.split("|");
    delete impacts[model.model];
    delete impactTargets[model.model];
    impacts = impacts;
    impactTargets = impactTargets;
    policySelections = { ...policySelections, [model.model]: value };
    busy = `policy:${model.model}`;
    error = "";
    try {
      await putPlacementPolicy(model.model, mode, raw ? raw.split(",") : []);
      await load();
    } catch (cause) {
      await refreshAfterError(cause, t("manualplacementpanel.could_not_update_model_policy"));
    } finally {
      busy = "";
    }
  }

  async function previewMove(model: ManualModelPlacement) {
    if (model.mode === "auto" || model.gpus.length === 0) return;
    busy = `preview:${model.model}`;
    error = "";
    try {
      const target = [...model.gpus];
      const impact = await previewPlacementMove(model.model, target) as MoveImpact;
      impacts = { ...impacts, [model.model]: impact };
      impactTargets = { ...impactTargets, [model.model]: target };
    } catch (cause) {
      await refreshAfterError(cause, t("manualplacementpanel.could_not_preview_the_move"));
    } finally {
      busy = "";
    }
  }

  async function confirmMove(model: ManualModelPlacement) {
    const target = impactTargets[model.model];
    if (!target || !impacts[model.model] || impacts[model.model].claimBlocked || impacts[model.model].planAction === "reject") return;
    busy = `move:${model.model}`;
    error = "";
    try {
      await applyPlacementMove(model.model, target);
      delete impacts[model.model];
      delete impactTargets[model.model];
      impactTargets = impactTargets;
      await load();
    } catch (cause) {
      await refreshAfterError(cause, t("manualplacementpanel.could_not_start_the_move"));
    } finally {
      busy = "";
    }
  }

  async function cancelMove(model: string) {
    busy = `cancel:${model}`;
    error = "";
    try {
      await cancelPlacementMove(model);
      await load();
    } catch (cause) {
      await refreshAfterError(cause, t("manualplacementpanel.could_not_cancel_the_move"));
    } finally {
      busy = "";
    }
  }

  function requestOptions(model: string): { value: string; label: string }[] {
    const config = status?.models.find((entry) => entry.model === model);
    if (!config) return [{ value: "", label: t("manualplacementpanel.use_model_policy") }];
    const options = [{ value: "", label: t("manualplacementpanel.use_model_policy") }, { value: "auto", label: t("manualplacementpanel.auto") }];
    for (const gpu of status?.gpus ?? []) {
      options.push({ value: `prefer|${gpu.uuid}`, label: `Prefer ${gpuLabel(gpu.uuid)}` });
      options.push({ value: `force|${gpu.uuid}`, label: `Force ${gpuLabel(gpu.uuid)}` });
    }
    if (config.splitGPUs.length > 1) {
      options.push({ value: `split|${config.splitGPUs.join(",")}`, label: `Split · ${config.splitGPUs.map(gpuLabel).join(" + ")}` });
    }
    for (const instance of status?.instances.filter((entry) => entry.model === model && !entry.draining) ?? []) {
      options.push({ value: `instance|${instance.id}`, label: `Instance ${instance.id} · ${instance.gpus.map(gpuLabel).join(", ")}` });
    }
    return options;
  }

  async function reassign(request: ManualPlacementStatus["requests"][number]) {
    const choice = requestTargets[request.id] ?? "";
    const [mode, raw = ""] = choice.split("|");
    busy = `request:${request.id}`;
    error = "";
    try {
      await reassignPlacementRequest(request.id, request.revision, request.model, mode, raw ? raw.split(",") : []);
      await load();
    } catch (cause) {
      await refreshAfterError(cause, t("manualplacementpanel.could_not_update_request_destination"));
    } finally {
      busy = "";
    }
  }

  const moveBlocked = (impact?: MoveImpact) => !impact || Boolean(impact.claimBlocked) || impact.planAction === "reject";
  function cancelPreview(model: string) {
    delete impacts[model];
    delete impactTargets[model];
    impacts = impacts;
    impactTargets = impactTargets;
  }
</script>

{#if !unavailable}
  {#if error}
    <div class="mb-3 rounded-md border border-destructive/50 bg-destructive/5 p-3 text-sm" role="alert">
      <div class="flex flex-wrap items-center justify-between gap-2"><span>{error}</span><Button variant="outline" size="sm" onclick={() => load()}>{t("manualplacementpanel.refresh")}</Button></div>
    </div>
  {/if}
  {#if loading && !status}
    <div class="rounded-lg border p-4 text-sm text-muted-foreground" aria-live="polite">{t("manualplacementpanel.loading_gpu_placement")}</div>
  {:else if status}
    {#if view === "hardware"}
      <section class="mb-4 space-y-3" aria-labelledby="placement-hardware-title">
        <div><h3 id="placement-hardware-title" class="text-lg font-semibold">{t("manualplacementpanel.gpu_placement")}</h3><p class="text-sm text-muted-foreground">{t("manualplacementpanel.scheduler_vram_accounting_and_processing_load_are_separate_measurement")}</p></div>
        {#if status.gpus.length === 0}
          <div class="rounded-lg border p-4 text-sm text-muted-foreground">{t("manualplacementpanel.no_gpu_devices_reported")}</div>
        {:else}
          <div class="grid gap-3 sm:grid-cols-2 2xl:grid-cols-3">
            {#each status.gpus as gpu (gpu.uuid)}
              {@const residents = status.instances.filter((instance) => instance.gpus.includes(gpu.uuid))}
              <article class="min-w-0 rounded-lg border p-4">
                <h4 class="truncate font-medium" title={gpu.uuid}>{gpuLabel(gpu.uuid)}</h4>
                <dl class="mt-3 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 text-sm">
                  <dt class="text-muted-foreground">{t("manualplacementpanel.vram_capacity")}</dt><dd>{gib(gpu.capacityBytes)}</dd>
                  <dt class="text-muted-foreground">{t("manualplacementpanel.used")}</dt><dd>{gib(gpu.usedBytes)}</dd>
                  <dt class="text-muted-foreground">{t("manualplacementpanel.reserved")}</dt><dd>{gib(gpu.reservedBytes)}</dd>
                  <dt class="text-muted-foreground">{t("manualplacementpanel.effective_free")}</dt><dd>{gib(gpu.effectiveBytes)}</dd>
                  <dt class="text-muted-foreground">{t("manualplacementpanel.external_vram")}</dt><dd>{gib(gpu.externalBytes)} · {gpu.memoryFresh ? t("manualplacementpanel.fresh") : t("manualplacementpanel.unavailable")}</dd>
                  <dt class="text-muted-foreground">{t("manualplacementpanel.processing_load")}</dt>
                  <dd>{gpu.loadPercent == null ? t("manualplacementpanel.unknown") : `${gpu.loadPercent.toFixed(1)}% · ${gpu.fresh ? t("manualplacementpanel.fresh") : t("manualplacementpanel.stale")}`}</dd>
                </dl>
                {#if gpu.unavailableReason}<p role="status" class="mt-2 text-sm text-destructive">{t("manualplacementpanel.gpu_unavailable")} {gpu.unavailableReason}{t("manualplacementpanel.new_loads_are_blocked")}</p>{/if}
                <h5 class="mt-4 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t("manualplacementpanel.resident_instances")}</h5>
                {#if residents.length === 0}<p class="mt-1 text-sm text-muted-foreground">{t("manualplacementpanel.none")}</p>{:else}
                  <ul class="mt-1 space-y-1 text-sm">
                    {#each residents as instance (`${instance.model}:${instance.id}`)}
                      <li class="break-words"><span class="font-medium">{instance.model}</span> · {stateLabel(instance.role)} · {instanceState(instance)} · {instance.active}/{instance.slots} {t("manualplacementpanel.active")}</li>
                    {/each}
                  </ul>
                {/if}
              </article>
            {/each}
          </div>
        {/if}
      </section>
    {:else}
      <section class="space-y-4" aria-labelledby="placement-controls-title">
        <div><h3 id="placement-controls-title" class="text-lg font-semibold">{t("manualplacementpanel.manual_gpu_placement")}</h3><p class="text-sm text-muted-foreground">{t("manualplacementpanel.policy_changes_take_effect_at_runtime_to_keep_them_after_restart_save_")}</p></div>

        {#if view === "models" && status.gpus.length}
          <section aria-label={t("manualplacementpanel.gpu_model_status")} class="grid gap-2 sm:grid-cols-2">
            {#each status.gpus as gpu, index (gpu.uuid)}
              {@const residents = status.instances.filter((instance) => instance.gpus.includes(gpu.uuid))}
              {@const readout = gpuReadouts[gpu.uuid]}
              <article class="rounded-lg border p-3 text-sm">
                <h4 class="font-semibold" title={gpu.uuid}>GPU {index}{#if readout} · {readout.name}{#if readout.temperature !== undefined} · {readout.temperature.toFixed(0)} °C{/if}{/if}</h4>
                <p class="text-muted-foreground">{gpu.usedBytes != null ? gib(gpu.usedBytes) : t("manualplacementpanel.usage_unavailable")} {t("manualplacementpanel.used_2")}{gpu.capacityBytes != null ? t("manualplacementpanel.of_capacity", { total: gib(gpu.capacityBytes) }) : ""}{gpu.externalBytes ? t("manualplacementpanel.by_other_processes", { used: gib(gpu.externalBytes) }) : ""}</p>
                {#if residents.length}
                  <ul class="mt-1 space-y-1">{#each residents as instance (`${instance.model}:${instance.id}`)}<li class="break-all">{instance.model} · {instance.active > 0 ? t("manualplacementpanel.working") : instance.state === "loading" ? t("manualplacementpanel.loading_state") : t("manualplacementpanel.idle")} · {instance.active} {t("manualplacementpanel.active")}</li>{/each}</ul>
                {:else}<p class="text-muted-foreground">{t("manualplacementpanel.no_model_resident")}</p>{/if}
              </article>
            {/each}
          </section>
          {#if activeRequests.some((request) => request.state === "pending")}
            <section aria-label={t("manualplacementpanel.gpu_request_queue")} class="rounded-lg border p-3 text-sm">
              <h4 class="font-semibold">{t("manualplacementpanel.waiting_requests")}</h4>
              <ul class="mt-1 space-y-1">{#each activeRequests.filter((request) => request.state === "pending") as request (request.id)}<li><span class="font-medium">{request.model}</span>: {requestExplanation(request)}</li>{/each}</ul>
            </section>
          {/if}
        {/if}

        <details open class="rounded-lg border">
          <summary class="cursor-pointer px-4 py-3 font-semibold">{t("manualplacementpanel.model_policies")}{status.models.length})</summary>
          {#if view === "models" && status.models.some((model) => !status?.instances.some((instance) => instance.model === model.model))}
            <label class="mx-4 mb-2 flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={showAllPolicies} />{t("manualplacementpanel.show_models_without_a_resident_instance")}</label>
          {/if}
          {#if status.models.length === 0}
            <p class="px-4 pb-4 text-sm text-muted-foreground">{t("manualplacementpanel.no_configured_local_models_are_available_for_placement_control")}</p>
          {:else}
            <div role="table" aria-label={t("manualplacementpanel.model_placement_policies")} class="divide-y">
              <div role="row" class="hidden grid-cols-[minmax(8rem,1fr)_minmax(12rem,1.3fr)_minmax(12rem,1.3fr)_auto] gap-3 bg-muted/40 px-4 py-2 text-xs font-medium text-muted-foreground sm:grid">
                <div role="columnheader">{t("manualplacementpanel.model")}</div><div role="columnheader">{t("manualplacementpanel.desired_policy")}</div><div role="columnheader">{t("manualplacementpanel.effective_placement")}</div><div role="columnheader">{t("manualplacementpanel.move")}</div>
              </div>
              {#each visiblePolicies as model (model.model)}
                {@const live = status.instances.filter((instance) => instance.model === model.model)}
                {@const impact = impacts[model.model]}
                <div role="row" class="grid gap-3 px-4 py-3 sm:grid-cols-[minmax(8rem,1fr)_minmax(12rem,1.3fr)_minmax(12rem,1.3fr)_auto] sm:items-center">
                  <div role="cell" class="min-w-0"><span class="mb-1 block text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.model")}</span><span class="break-all font-medium">{model.model}</span></div>
                  <div role="cell" class="min-w-0">
                    <label class="grid gap-1 text-sm"><span class="text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.desired_policy")}</span>
                      <select class="h-9 w-full rounded-md border bg-background px-2" aria-label={t("manualplacementpanel.desired_policy_for", { model: model.model })} value={policySelections[model.model] ?? policyValue(model)} disabled={busy !== ""} onchange={(event) => changePolicy(model, event.currentTarget.value)}>
                        <option value="auto">{t("manualplacementpanel.auto")}</option>
                        {#each status.gpus as gpu, index (gpu.uuid)}
                          <option value={`prefer|${gpu.uuid}`} title={gpu.uuid}>{t("manualplacementpanel.prefer_gpu")} {index} · {shortGPU(gpu.uuid)}</option>
                          <option value={`force|${gpu.uuid}`} title={gpu.uuid}>{t("manualplacementpanel.force_gpu")} {index} · {shortGPU(gpu.uuid)}</option>
                        {/each}
                        {#if model.splitGPUs.length > 1}<option value={`split|${model.splitGPUs.join(",")}`} title={model.splitGPUs.join(", ")}>{t("manualplacementpanel.split")} {model.splitGPUs.map(gpuLabel).join(" + ")}</option>{/if}
                      </select>
                    </label>
                  </div>
                  <div role="cell" class="min-w-0 text-sm"><span class="mb-1 block text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.effective_placement")}</span>
                    {#if live.length}{#each live as instance, i (`${instance.model}:${instance.id}`)}{#if i}<br />{/if}<span title={instance.gpus.join(", ")}>{instance.id} · {instance.gpus.map(gpuLabel).join(", ")}</span> · {instanceState(instance)}{/each}{:else}<span class="text-muted-foreground">{t("manualplacementpanel.no_resident_instance")}</span>{/if}
                  </div>
                  <div role="cell" class="flex flex-wrap items-center gap-2"><span class="w-full text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.move")}</span>
                    {#if model.mode !== "auto" && model.gpus.length}<Button variant="outline" size="sm" disabled={busy !== ""} onclick={() => previewMove(model)}>{t("manualplacementpanel.preview_move")}</Button>{:else}<span class="text-xs text-muted-foreground">{t("manualplacementpanel.auto_placement")}</span>{/if}
                  </div>
                  {#if impact}
                    <div class="rounded-md bg-muted/50 p-3 text-sm sm:col-span-4" aria-live="polite">
                      <p>{t("manualplacementpanel.preview_target")} {impactTargets[model.model]?.map(gpuLabel).join(", ") || t("manualplacementpanel.unknown")}</p>
                      <p>{t("manualplacementpanel.plan")} {String(impact.planAction ?? "unknown")} · {String(impact.planReason ?? "")}</p>
                      <p>{t("manualplacementpanel.active_requests")} {String(impact.activeRequests ?? "unknown")} {t("manualplacementpanel.victims")} {Array.isArray(impact.victims) ? impact.victims.join(", ") || "none" : "unknown"}</p>
                      {#if impact.planDetail}<p class="mt-1 text-muted-foreground">{String(impact.planDetail)}</p>{/if}
                      {#if impact.claimBlocked}<p class="mt-1 text-destructive">{t("manualplacementpanel.a_queued_request_has_reserved_this_capacity")}</p>{/if}
                      <div class="mt-2 flex flex-wrap gap-2">
                        <Button size="sm" disabled={busy !== "" || moveBlocked(impact)} onclick={() => confirmMove(model)}>{t("manualplacementpanel.confirm_move")}</Button>
                        <Button size="sm" variant="ghost" disabled={busy !== ""} onclick={() => cancelPreview(model.model)}>{t("manualplacementpanel.cancel_preview")}</Button>
                      </div>
                    </div>
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </details>

        {#if status.moves.length || activeRequests.length}
        {#if status.moves.length}
          <section aria-labelledby="pending-moves-title" class="rounded-lg border p-4">
            <h4 id="pending-moves-title" class="font-semibold">{t("manualplacementpanel.pending_moves")}</h4>
            <ul class="mt-2 space-y-2">
              {#each status.moves as move (move.model)}
                <li class="flex flex-wrap items-center justify-between gap-2 text-sm"><span title={move.gpus.join(", ")}>{move.model} · {stateLabel(move.state)} · {move.gpus.map(gpuLabel).join(", ")}</span><Button size="sm" variant="outline" disabled={busy !== ""} onclick={() => cancelMove(move.model)}>{t("manualplacementpanel.cancel_move")}</Button></li>
              {/each}
            </ul>
          </section>
        {/if}

        {#if activeRequests.length}<section class="rounded-lg border p-4" aria-labelledby="placement-queue-title">
          <h4 id="placement-queue-title" class="font-semibold">{t("manualplacementpanel.active_and_pending_requests")}</h4>
          {#if activeRequests.length > 0}
            <div class="mt-3 overflow-x-auto">
              <table class="w-full min-w-[760px] text-left text-sm">
                <thead class="border-b text-xs text-muted-foreground"><tr><th class="p-2">{t("manualplacementpanel.model_id")}</th><th class="p-2">{t("manualplacementpanel.client")}</th><th class="p-2">{t("manualplacementpanel.instance_gpu")}</th><th class="p-2">{t("manualplacementpanel.state_reason")}</th><th class="p-2">{t("manualplacementpanel.destination")}</th><th class="p-2"></th></tr></thead>
                <tbody class="divide-y">
                  {#each activeRequests as request (request.id)}
                    {@const instance = status.instances.find((entry) => entry.id === request.destination)}
                    <tr>
                      <td class="max-w-56 p-2"><div class="break-all font-medium">{request.model}</div><div class="text-xs text-muted-foreground">{request.id} · r{request.revision}</div></td>
                      <td class="max-w-48 break-all p-2">{request.client || t("manualplacementpanel.unknown")}</td>
                      <td class="max-w-56 break-all p-2">{instance ? `${instance.id} · ${instance.gpus.map(gpuLabel).join(", ")}` : request.destination || t("manualplacementpanel.unknown")}</td>
                      <td class="max-w-56 p-2">{stateLabel(request.state)}<div class="text-xs text-muted-foreground">{request.reason || "—"}</div></td>
                      <td class="p-2">
                        {#if request.state === "pending"}
                          <select class="h-8 max-w-56 rounded-md border bg-background px-2" aria-label={t("manualplacementpanel.new_destination_for", { id: request.id })} value={requestTargets[request.id] ?? ""} disabled={busy !== ""} onchange={(event) => requestTargets = { ...requestTargets, [request.id]: event.currentTarget.value }}>
                            {#each requestOptions(request.model) as option (option.value)}<option value={option.value} title={option.value}>{option.label}</option>{/each}
                          </select>
                        {:else}{t("manualplacementpanel.read_only")}{/if}
                      </td>
                      <td class="p-2">{#if request.state === "pending"}<Button size="sm" variant="outline" disabled={busy !== ""} onclick={() => reassign(request)}>{t("manualplacementpanel.apply")}</Button>{/if}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </section>{/if}
        {/if}
      </section>
    {/if}
  {/if}
{/if}
