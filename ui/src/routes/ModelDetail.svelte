<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { params } from "svelte-spa-router";
  import { models, pausedModels } from "../stores/api";
  import { modelStateLabel, loadingMessage, loadingPercent, queuedModelStatus, statusDotColor } from "../stores/modelLoad";
  import { fetchManualPlacement, placementRevision, placementStatus } from "../stores/manualPlacement";
  import type { Model } from "../lib/types";
  import ModelLoadButton from "../components/ModelLoadButton.svelte";
  import ModelLockButton from "../components/ModelLockButton.svelte";
  import CopyableId from "../components/CopyableId.svelte";
  import Tag from "../components/Tag.svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Tabs, TabsList, TabsTrigger, TabsContent } from "$lib/components/ui/tabs/index.js";
  import { ExternalLink, Lock } from "@lucide/svelte";
  import ActivityView from "../components/ActivityView.svelte";
  import ModelLogsTab from "../components/model/ModelLogsTab.svelte";
  import ModelConversationsTab from "../components/model/ModelConversationsTab.svelte";
  import ModelDetailsTab from "../components/model/ModelDetailsTab.svelte";
  import { modelServerPath } from "../lib/modelUtils";
  import { formatAbsoluteTime, formatUptime } from "../lib/format";

  let modelId = $derived($params?.id ?? "");

  // Resolve the route param to a model record by ID, falling back to an
  // alias match so links to alias targets (e.g. selector targets) resolve.
  let model = $derived<Model | undefined>(
    $models.find((m) => m.id === modelId) ??
      $models.find((m) => m.aliases?.includes(modelId)),
  );
  let resolvedId = $derived(model?.id ?? modelId);
  let isLocked = $derived(!!model && $pausedModels[model.id] === true);
  // Only show a separate name when it differs from the ID, so the ID isn't
  // displayed twice.
  let hasName = $derived(!!model?.name && model.name !== model.id);

  // Uptime ticks once a second while the model is ready. It counts from
  // readyAt, which is on this browser's clock, so it works even when the
  // server's clock differs; readySince is only shown in the tooltip.
  let readySince = $derived(model?.readySince);
  let readyAt = $derived(model?.readyAt);
  let isReady = $derived(readyAt !== undefined);
  let now = $state(Date.now());
  // Re-runs when a status update moves readyAt, so `now` is never older
  // than readyAt's anchor.
  $effect(() => {
    if (readyAt === undefined) return;
    now = Date.now();
    const timer = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(timer);
  });
  let uptime = $derived(readyAt !== undefined ? formatUptime(now - readyAt) : "");

  // Loading progress the upstream reports through its health check while starting.
  let percent = $derived(loadingPercent(model));
  let queued = $derived(queuedModelStatus(model, $models, $placementStatus));
  let message = $derived(
    queued
      ? (queued.waitingFor ? t("modeldetail.waiting_for", { model: queued.waitingFor }) : t("modeldetail.waiting_to_load"))
      : model?.noRoomWith
        ? t("modeldetail.no_room_with", { model: model.noRoomWith })
        : loadingMessage(model),
  );
  let placed = $derived($placementStatus?.models.find((m) => m.model === resolvedId));
  let savesContexts = $derived(placed?.savesContexts ?? false);
  $effect(() => {
    void $placementRevision;
    void fetchManualPlacement().catch(() => {});
  });
  let tab = $state("activity");
  $effect(() => {
    if (tab === "conversations" && !savesContexts) tab = "activity";
  });
  let loadedBy = $derived($models.filter((m) => m.loadWith?.includes(resolvedId)).map((m) => m.id));
</script>

<div class="flex h-full flex-col gap-3 overflow-y-auto p-0 sm:gap-4 sm:p-2">
  {#if !model}
    <Card.Root class="shrink-0 p-6">
      <p class="text-muted-foreground">{t("modeldetail.not_found", { model: modelId })}</p>
      <a href="/" class="text-primary hover:underline">{t("modeldetail.back_to_playground")}</a>
    </Card.Root>
  {:else}
    <Card.Root class={`shrink-0 gap-0 overflow-hidden py-0 ${isLocked ? "bg-warning/10 relative" : ""}`}>
      {#if isLocked}
        <span class="bg-warning absolute inset-y-1 left-0 w-0.5 rounded-full" aria-hidden="true"></span>
      {/if}
      <Card.Header class="shrink-0 gap-2 px-4 py-3">
        <div class="flex items-start gap-2">
          <div class="flex min-w-0 flex-1 flex-col gap-1">
            <div class="flex flex-wrap items-center gap-2">
              {#if hasName}
                <Card.Title class="text-lg break-words">{model.name}</Card.Title>
              {:else}
                <Card.Title class="-ml-1 text-lg">
                  <CopyableId value={model.id} />
                </Card.Title>
              {/if}
              {#if isLocked}
                <Tag class="border-warning/40 bg-warning/15 text-warning inline-flex shrink-0 items-center gap-1 border px-1.5 text-[0.625rem] uppercase">
                  <Lock class="size-3" aria-hidden="true" />Locked
                </Tag>
              {/if}
            </div>
            <div class="text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
              {#if hasName}
                <CopyableId value={model.id} class="-ml-1 font-mono text-xs" />
              {/if}
              <span class="text-xs uppercase tracking-wide">{modelStateLabel(queued ? "queued" : model.state)}</span>
              {#if percent !== undefined}
                <span class="text-xs tabular-nums">{percent}%</span>
              {/if}
              {#if isReady}
                <span class="text-xs" title={readySince ? t("modeldetail.ready_since", { time: formatAbsoluteTime(readySince) }) : undefined}>
                  {t("modeldetail.uptime", { uptime })}
                </span>
              {/if}
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-2">
            {#if !model.peerID}
              <a
                href={modelServerPath(resolvedId)}
                target="_blank"
                rel="noopener noreferrer"
                class="text-muted-foreground hover:text-foreground"
                title={t("modeldetail.open_model_server")}
                aria-label={t("modeldetail.open_model_server")}
              >
                <ExternalLink class="size-4" />
              </a>
              <ModelLockButton {model} />
              <ModelLoadButton {model} size="sm" />
            {/if}
          </div>
        </div>
        {#if model.description}
          <p class="text-muted-foreground text-sm"><em>{model.description}</em></p>
        {/if}
        {#if message}
          <p class="text-muted-foreground text-xs break-words">{message}</p>
        {/if}
        {#if model.aliases && model.aliases.length > 0}
          <div class="text-muted-foreground flex flex-wrap items-center gap-x-1 gap-y-1 text-xs">
            <span>{t("modeldetail.aliases")}</span>
            {#each model.aliases as alias (alias)}
              <CopyableId value={alias} class="font-mono" />
            {/each}
          </div>
        {/if}
        {#if model.loadWith?.length}
          <p class="text-muted-foreground text-xs break-words">{t("modeldetail.loads_with", { models: model.loadWith.join(", ") })}</p>
        {/if}
        {#if placed?.contextsInRAM !== undefined}
          <p class="text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
            <span>{t("modeldetail.contexts_saved")}</span>
            <span>{t("modeldetail.contexts_ram")} <strong class="text-foreground font-medium">{t(placed.contextsInRAM ? "modeldetail.on" : "modeldetail.off")}</strong></span>
            <span>{t("modeldetail.contexts_disk")} <strong class="text-foreground font-medium">{t(savesContexts ? "modeldetail.on" : "modeldetail.off")}</strong></span>
            <a class="text-foreground underline" href={"#/manager?edit=" + encodeURIComponent(resolvedId) + "&at=contexts"} aria-label={t("modeldetail.contexts_change_label")}>{t("modeldetail.contexts_change")}</a>
          </p>
        {/if}
        {#if loadedBy.length}
          <p class="text-muted-foreground text-xs break-words">{t("modeldetail.loaded_by", { models: loadedBy.join(", ") })}</p>
        {/if}
      </Card.Header>
      <!-- Load status bar; the state text in the header carries it for screen readers. -->
      {#if percent !== undefined}
        <!-- The upstream reports progress, so fill the bar to it instead of pulsing. -->
        <div aria-hidden="true" class="bg-muted h-1 w-full shrink-0">
          <div class="bg-warning h-full transition-[width] duration-500" style:width="{percent}%"></div>
        </div>
      {:else}
        <div
          aria-hidden="true"
          class={`h-1 w-full shrink-0 transition-colors ${queued ? "bg-warning" : statusDotColor(model)}`}
          class:animate-pulse={queued !== undefined || model.state === "starting" || model.state === "stopping"}
        ></div>
      {/if}
    </Card.Root>

    <Tabs bind:value={tab} class="min-h-[min(20rem,70vh)] flex-1">
      <TabsList variant="line">
        <TabsTrigger value="activity">{t("modeldetail.activity")}</TabsTrigger>
        <TabsTrigger value="logs">{t("modeldetail.logs")}</TabsTrigger>
        {#if savesContexts}
          <TabsTrigger value="conversations">{t("modeldetail.conversations")}</TabsTrigger>
        {/if}
        <TabsTrigger value="details">{t("modeldetail.details")}</TabsTrigger>
      </TabsList>

      <!-- Activity -->
      <TabsContent value="activity">
        {#key resolvedId}
          <ActivityView modelId={resolvedId} />
        {/key}
      </TabsContent>

      <!-- Logs -->
      <TabsContent value="logs" class="min-h-0 flex-1">
        <ModelLogsTab modelId={resolvedId} />
      </TabsContent>

      {#if savesContexts}
        <TabsContent value="conversations">
          {#key resolvedId}
            <ModelConversationsTab modelId={resolvedId} />
          {/key}
        </TabsContent>
      {/if}

      <!-- Details -->
      <TabsContent value="details">
        <ModelDetailsTab model={model} />
      </TabsContent>
    </Tabs>
  {/if}
</div>
