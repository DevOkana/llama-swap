<script lang="ts">
  import { stateLabel } from "$lib/i18n/states.js";
  import { t } from "$lib/i18n/index.svelte.js";
  import { onMount } from "svelte";
  import { fetchPerformance } from "../stores/api";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card/index.js";
  import Tag from "./Tag.svelte";
  import { ChevronDown, CircuitBoard, Copy } from "@lucide/svelte";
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
  import { gpuName } from "../lib/gpuNames";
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
  const gpuLabel = (uuid: string) => gpuName(uuid, status?.gpus);
  const instanceState = (instance: { draining: boolean; state: string; active: number }) =>
    instance.draining ? t("manualplacementpanel.draining") : instance.state === "loading" ? t("manualplacementpanel.loading") : instance.active > 0 ? t("manualplacementpanel.active_alt") : stateLabel(instance.state).toUpperCase();
  let activeRequests = $derived(status?.requests.filter((request) => request.state === "active" || request.state === "pending") ?? []);
  const hasCopies = (model: ManualModelPlacement) => model.replicaSettings?.["placement.replicaQueueThreshold"] !== undefined;
  let visiblePolicies = $derived((status?.models ?? []).filter((model) => showAllPolicies || hasCopies(model) || status?.instances.some((instance) => instance.model === model.model)));
  let policiesOpen = $state(true);
  let pendingCount = $derived(activeRequests.filter((request) => request.state === "pending").length);
  // One line per model and reason: ten requests waiting for the same thing are one fact.
  let waitingGroups = $derived.by(() => {
    const groups = new Map<string, { model: string; text: string; count: number }>();
    for (const request of activeRequests) {
      if (request.state !== "pending") continue;
      const text = requestExplanation(request);
      const key = `${request.model}\n${text}`;
      const group = groups.get(key);
      if (group) group.count++;
      else groups.set(key, { model: request.model, text, count: 1 });
    }
    return [...groups.values()];
  });
  const usedPercent = (gpu: { usedBytes: number | null; capacityBytes: number | null }) =>
    gpu.usedBytes == null || !gpu.capacityBytes ? 0 : Math.min(100, (100 * gpu.usedBytes) / gpu.capacityBytes);
  function copyLabel(model: ManualModelPlacement): string {
    const setting = model.replicaSettings?.["placement.replicaQueueThreshold"];
    if (!setting) return t("manualplacementpanel.copy_off");
    if (setting.source === "manual") {
      return setting.value ? t("manualplacementpanel.copy_from_waiting", { count: setting.value }) : t("manualplacementpanel.copy_by_savings");
    }
    if (setting.value !== undefined) return t("manualplacementpanel.copy_auto_from_waiting", { count: setting.value });
    return setting.source === "measured" ? t("manualplacementpanel.copy_auto_not_worthwhile") : t("manualplacementpanel.copy_auto_pending");
  }
  const waitTexts: Record<string, string> = $derived({
    "compatible-saturated": t("manualplacementpanel.waiting_for_a_free_slot_on_a_running_copy_of_the_model"),
    "conversation-copy-busy": t("manualplacementpanel.waiting_for_the_copy_that_holds_this_conversation"),
    "replica-below-threshold": t("manualplacementpanel.waiting_for_more_queued_requests_to_reach_the_replica_threshold"),
    "replica-insufficient-savings": t("manualplacementpanel.waiting_because_the_estimated_time_savings_are_too_small_to_start_a_second_"),
    "replica-no-empty-gpu": t("manualplacementpanel.waiting_for_an_empty_eligible_gpu_for_a_second_copy"),
    "replica-queue-threshold": t("manualplacementpanel.the_queue_threshold_permits_a_second_copy"),
    "replica-proactive-threshold": t("manualplacementpanel.recent_requests_opened_a_second_copy_early"),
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
    request.reasonCode === "host-memory" ? `${t("manualplacementpanel.waiting_for_host_memory")} ${request.reason?.replace(/^host-memory: /, "") ?? ""}` :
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
              <Card.Root class="min-w-0 gap-0 p-4">
                <h4 class="truncate pb-0 text-sm font-medium" title={gpu.uuid}>{gpuLabel(gpu.uuid)}</h4>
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
                <h5 class="mt-4 pb-0 text-xs font-medium text-muted-foreground">{t("manualplacementpanel.resident_instances")}</h5>
                {#if residents.length === 0}<p class="mt-1 text-sm text-muted-foreground">{t("manualplacementpanel.none")}</p>{:else}
                  <ul class="mt-1 space-y-1 text-sm">
                    {#each residents as instance (`${instance.model}:${instance.id}`)}
                      <li class="break-words"><span class="font-medium">{instance.model}</span> · {stateLabel(instance.role)} · {instanceState(instance)} · {instance.active}/{instance.slots} {t("manualplacementpanel.active")}</li>
                    {/each}
                  </ul>
                {/if}
              </Card.Root>
            {/each}
          </div>
        {/if}
      </section>
    {:else}
      <section class="flex flex-col gap-3 sm:gap-4" aria-label={t("manualplacementpanel.manual_gpu_placement")}>
        <Card.Root class="shrink-0 gap-0 overflow-hidden py-0">
          <Card.Header class="shrink-0 border-b px-3 py-2.5 sm:px-4">
            <div class="flex items-center gap-2">
              <CircuitBoard class="size-4 shrink-0" aria-hidden="true" />
              <Card.Title class="text-sm">{t("manualplacementpanel.graphics_cards")}</Card.Title>
              <span class="text-muted-foreground text-xs">{status.gpus.length}</span>
              {#if pendingCount}<Tag class="bg-warning/15 text-foreground ml-auto">{t("manualplacementpanel.waiting_count", { count: pendingCount })}</Tag>{/if}
            </div>
          </Card.Header>
          <Card.Content class="p-0">
            {#if status.gpus.length === 0}
              <p class="text-muted-foreground px-3 py-6 text-center text-sm sm:px-4">{t("manualplacementpanel.no_gpu_devices_reported")}</p>
            {:else}
              <div class="bg-border grid gap-px sm:grid-cols-2" role="group" aria-label={t("manualplacementpanel.gpu_model_status")}>
                {#each status.gpus as gpu, index (gpu.uuid)}
                  {@const residents = status.instances.filter((instance) => instance.gpus.includes(gpu.uuid))}
                  {@const readout = gpuReadouts[gpu.uuid]}
                  <article class="bg-card min-w-0 space-y-3 p-3 text-sm sm:p-4">
                    <div class="space-y-1.5">
                      <div class="flex flex-wrap items-baseline justify-between gap-x-3">
                        <h4 class="pb-0 text-sm font-medium" title={gpu.uuid}>GPU {index}{#if readout}<span class="text-muted-foreground font-normal"> {readout.name}{#if readout.temperature !== undefined}, {readout.temperature.toFixed(0)} °C{/if}</span>{/if}</h4>
                        <span class="text-muted-foreground text-xs tabular-nums">{gpu.usedBytes != null ? gib(gpu.usedBytes) : t("manualplacementpanel.usage_unavailable")}{gpu.capacityBytes != null ? t("manualplacementpanel.of_capacity", { total: gib(gpu.capacityBytes) }) : ""}{gpu.externalBytes ? t("manualplacementpanel.by_other_processes", { used: gib(gpu.externalBytes) }) : ""}</span>
                      </div>
                      <div class="bg-muted h-1.5 overflow-hidden rounded-full" aria-hidden="true"><div class="bg-foreground/60 h-full transition-[width] duration-500 motion-reduce:transition-none" style:width="{usedPercent(gpu)}%"></div></div>
                      {#if gpu.unavailableReason}<p role="status" class="text-destructive text-xs">{t("manualplacementpanel.gpu_unavailable")} {gpu.unavailableReason}{t("manualplacementpanel.new_loads_are_blocked")}</p>{/if}
                    </div>
                    {#if residents.length}
                      <ul class="space-y-2.5">
                        {#each residents as instance (`${instance.model}:${instance.id}`)}
                          <li class="space-y-1.5">
                            <div class="flex items-start gap-2">
                              <a class="min-w-0 flex-1 font-medium break-all hover:underline" href={"#/models/" + encodeURIComponent(instance.model)}>{instance.model}</a>
                              {#if instance.role === "replica"}<span class="shrink-0" title={waitTexts[instance.reasonCode ?? ""]}><Tag class="bg-primary/15 text-foreground">{t("manualplacementpanel.second_copy")}</Tag></span>{/if}
                            </div>
                            <div class="flex items-center gap-2">
                              {#if instance.slots > 0 && instance.slots <= 16}
                                <span class="flex flex-1 gap-1" aria-hidden="true">
                                  {#each { length: instance.slots } as _, slot}
                                    <span class={`h-2 max-w-16 flex-1 rounded-sm ${instance.state === "loading" ? "bg-warning/50 animate-pulse motion-reduce:animate-none" : slot < instance.active ? "bg-primary" : "bg-muted"}`}></span>
                                  {/each}
                                </span>
                              {/if}
                              <span class="text-muted-foreground ml-auto text-xs tabular-nums">
                                {#if instance.draining}{t("manualplacementpanel.state_draining")}{:else if instance.state === "loading"}{t("manualplacementpanel.loading_state")}{:else}{t("manualplacementpanel.slots_in_use", { active: instance.active, slots: instance.slots })}{/if}
                              </span>
                            </div>
                          </li>
                        {/each}
                      </ul>
                    {:else}
                      <p class="text-muted-foreground">{t("manualplacementpanel.free_card")}</p>
                    {/if}
                  </article>
                {/each}
              </div>
              {#if waitingGroups.length}
                <section class="border-t px-3 py-2.5 sm:px-4" aria-label={t("manualplacementpanel.gpu_request_queue")}>
                  <ul class="space-y-1.5 text-sm">
                    {#each waitingGroups as group (`${group.model}:${group.text}`)}
                      <li class="flex items-baseline gap-3">
                        <span class="w-6 shrink-0 text-right font-medium tabular-nums">{group.count}</span>
                        <span class="min-w-0"><span class="font-medium break-all">{group.model}</span> <span class="text-muted-foreground">{group.text}</span></span>
                      </li>
                    {/each}
                  </ul>
                </section>
              {/if}
            {/if}
          </Card.Content>
        </Card.Root>

        <Card.Root class="shrink-0 gap-0 overflow-hidden py-0">
          <Card.Header class="shrink-0 border-b px-3 py-2.5 sm:px-4">
            <button type="button" class="flex w-full cursor-pointer items-center gap-2" onclick={() => policiesOpen = !policiesOpen} aria-expanded={policiesOpen}>
              <Card.Title class="text-sm">{t("manualplacementpanel.distribution_by_model")}</Card.Title>
              <span class="text-muted-foreground text-xs">{status.models.length}</span>
              <ChevronDown class={`text-muted-foreground ml-auto size-4 shrink-0 transition-transform ${policiesOpen ? "" : "-rotate-90"}`} aria-hidden="true" />
            </button>
          </Card.Header>
          {#if policiesOpen}<Card.Content class="p-0">
          {#if status.models.length === 0}
            <p class="text-muted-foreground px-3 py-6 text-center text-sm sm:px-4">{t("manualplacementpanel.no_configured_local_models_are_available_for_placement_control")}</p>
          {:else}
            <div role="table" aria-label={t("manualplacementpanel.model_placement_policies")} class="divide-y">
              <div role="row" class="bg-muted/30 text-muted-foreground hidden sm:grid-cols-[minmax(9rem,1.2fr)_minmax(10rem,1fr)_minmax(9rem,1fr)_minmax(9rem,1fr)_9rem] gap-3 px-4 py-1.5 text-xs sm:grid">
                <div role="columnheader">{t("manualplacementpanel.model")}</div><div role="columnheader">{t("manualplacementpanel.desired_policy")}</div><div role="columnheader">{t("manualplacementpanel.effective_placement")}</div><div role="columnheader">{t("manualplacementpanel.second_copy")}</div><div role="columnheader">{t("manualplacementpanel.move")}</div>
              </div>
              {#each visiblePolicies as model (model.model)}
                {@const live = status.instances.filter((instance) => instance.model === model.model)}
                {@const impact = impacts[model.model]}
                <div role="row" class="hover:bg-muted/50 grid gap-3 px-3 py-2.5 sm:px-4 sm:grid-cols-[minmax(9rem,1.2fr)_minmax(10rem,1fr)_minmax(9rem,1fr)_minmax(9rem,1fr)_9rem] sm:items-center">
                  <div role="cell" class="min-w-0"><span class="mb-1 block text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.model")}</span><span class="break-all font-medium">{model.model}</span></div>
                  <div role="cell" class="min-w-0">
                    <label class="grid gap-1 text-sm"><span class="text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.desired_policy")}</span>
                      <select class="h-9 w-full rounded-md border bg-background px-2" aria-label={t("manualplacementpanel.desired_policy_for", { model: model.model })} value={policySelections[model.model] ?? policyValue(model)} disabled={busy !== ""} onchange={(event) => changePolicy(model, event.currentTarget.value)}>
                        <option value="auto">{t("manualplacementpanel.auto")}</option>
                        {#each status.gpus as gpu, index (gpu.uuid)}
                          <option value={`prefer|${gpu.uuid}`} title={gpu.uuid}>{t("manualplacementpanel.prefer_gpu")} {index}</option>
                          <option value={`force|${gpu.uuid}`} title={gpu.uuid}>{t("manualplacementpanel.force_gpu")} {index}</option>
                        {/each}
                        {#if model.splitGPUs.length > 1}<option value={`split|${model.splitGPUs.join(",")}`} title={model.splitGPUs.join(", ")}>{t("manualplacementpanel.split")} {model.splitGPUs.map(gpuLabel).join(" + ")}</option>{/if}
                      </select>
                    </label>
                  </div>
                  <div role="cell" class="min-w-0 text-sm"><span class="mb-1 block text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.effective_placement")}</span>
                    {#if live.length}{#each live as instance (`${instance.model}:${instance.id}`)}<span class="block" title={`${instance.id} · ${instance.gpus.join(", ")}`}>{instance.gpus.map(gpuLabel).join(" + ")} <span class="text-muted-foreground">{instance.active > 0 ? t("manualplacementpanel.working") : instance.state === "loading" ? t("manualplacementpanel.loading_state") : t("manualplacementpanel.idle")}</span></span>{/each}{:else}<span class="text-muted-foreground">{t("manualplacementpanel.no_resident_instance")}</span>{/if}
                  </div>
                  <div role="cell" class="min-w-0 text-sm"><span class="text-muted-foreground mb-1 block text-xs sm:hidden">{t("manualplacementpanel.second_copy")}</span>
                    <a class="hover:bg-muted -mx-2 inline-flex items-center gap-1.5 rounded-md px-2 py-1" href={"#/manager?edit=" + encodeURIComponent(model.model)} aria-label={t("manualplacementpanel.configure_second_copy", { model: model.model })} title={t("manualplacementpanel.configure_second_copy", { model: model.model })}>
                      <Copy class={`size-3.5 shrink-0 ${hasCopies(model) ? "text-primary" : "text-muted-foreground"}`} aria-hidden="true" /><span class="underline decoration-dotted underline-offset-4">{copyLabel(model)}</span>
                    </a>
                    {#if model.replicaProactive}
                      {@const early = model.replicaProactive}
                      <span class="text-muted-foreground block text-xs">{early.cooldownSeconds ? t("manualplacementpanel.early_copy_cooldown", { seconds: early.cooldownSeconds }) : t("manualplacementpanel.early_copy", { recent: early.recentRequests, requests: early.requests, seconds: early.windowSeconds })}</span>
                      {#if early.started}<span class="text-muted-foreground block text-xs">{t("manualplacementpanel.early_copy_history", { started: early.started, unused: early.unused })}</span>{/if}
                    {/if}
                  </div>
                  <div role="cell" class="flex flex-wrap items-center gap-2"><span class="w-full text-xs text-muted-foreground sm:hidden">{t("manualplacementpanel.move")}</span>
                    {#if model.mode !== "auto" && model.gpus.length}<Button variant="outline" size="sm" disabled={busy !== ""} onclick={() => previewMove(model)}>{t("manualplacementpanel.preview_move")}</Button>{:else}<span class="text-xs text-muted-foreground">{t("manualplacementpanel.auto_placement")}</span>{/if}
                  </div>
                  {#if impact}
                    <div class="rounded-md bg-muted/50 p-3 text-sm sm:col-span-5" aria-live="polite">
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
            <div class="text-muted-foreground flex flex-wrap items-center justify-between gap-x-6 gap-y-2 border-t px-3 py-2.5 text-xs sm:px-4">
              <p class="max-w-prose">{t("manualplacementpanel.policy_note")}</p>
              {#if status.models.some((model) => !hasCopies(model) && !status?.instances.some((instance) => instance.model === model.model))}
                <label class="flex items-center gap-2"><input type="checkbox" class="accent-primary" bind:checked={showAllPolicies} />{t("manualplacementpanel.show_models_without_a_resident_instance")}</label>
              {/if}
            </div>
          {/if}
          </Card.Content>{/if}
        </Card.Root>

        {#if status.moves.length || activeRequests.length}
        {#if status.moves.length}
          <section aria-labelledby="pending-moves-title" class="bg-card ring-foreground/10 rounded-xl p-4 text-sm ring-1">
            <h4 id="pending-moves-title" class="pb-0 text-sm font-medium">{t("manualplacementpanel.pending_moves")}</h4>
            <ul class="mt-2 space-y-2">
              {#each status.moves as move (move.model)}
                <li class="flex flex-wrap items-center justify-between gap-2 text-sm"><span title={move.gpus.join(", ")}>{move.model} · {stateLabel(move.state)} · {move.gpus.map(gpuLabel).join(", ")}</span><Button size="sm" variant="outline" disabled={busy !== ""} onclick={() => cancelMove(move.model)}>{t("manualplacementpanel.cancel_move")}</Button></li>
              {/each}
            </ul>
          </section>
        {/if}

        {#if activeRequests.length}<section class="bg-card ring-foreground/10 rounded-xl p-4 text-sm ring-1" aria-labelledby="placement-queue-title">
          <h4 id="placement-queue-title" class="pb-0 text-sm font-medium">{t("manualplacementpanel.active_and_pending_requests")}</h4>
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
                      <td class="max-w-56 p-2">{stateLabel(request.state)}</td>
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
