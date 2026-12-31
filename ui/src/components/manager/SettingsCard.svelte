<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { taskMessage } from "$lib/taskText";
  import { onMount } from "svelte";
  import { KeyRound, LoaderCircle, Lock } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as Dialog from "$lib/components/ui/dialog";
  import { provideManagerSession } from "$lib/managerSession.svelte";
  import { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import LoginDialog from "./LoginDialog.svelte";
  import MemoryLimit from "./MemoryLimit.svelte";
  import SettingsDisks from "./SettingsDisks.svelte";
  import SettingsTemplates from "./SettingsTemplates.svelte";
  import ModelsCard from "./ModelsCard.svelte";
  import RouterCard from "./RouterCard.svelte";
  import StartupFlags from "./StartupFlags.svelte";
  import Message from "./Message.svelte";
  import StoragePanel from "./StoragePanel.svelte";
  import ConfigBackups from "./ConfigBackups.svelte";

  const m = new SettingsStore();
  provideManagerSession(m);
  onMount(() => m.mount());
</script>

<div class="grid min-w-0 items-start gap-4 xl:grid-cols-2">
<div class="grid min-w-0 gap-4">
<section class="min-w-0 space-y-3 rounded-lg border p-4 text-sm" aria-labelledby="manager-settings-title">
  <header class="flex items-center justify-between gap-3">
    <h4 id="manager-settings-title" class="text-sm font-semibold text-muted-foreground">{t("settingscard.model_manager")}</h4>
    {#if m.response}
      <Button variant="ghost" size="sm" disabled={m.loading} onclick={() => m.lock()}><Lock />{t("settingscard.lock")}</Button>
    {:else if m.loading}<LoaderCircle class="size-4 animate-spin" aria-label={t("settingscard.loading_settings")} />
    {:else if !m.disabled}
      <Button variant="outline" size="sm" onclick={() => (m.login = true)}><KeyRound />{t("settingscard.sign_in")}</Button>
    {/if}
  </header>
  {#if m.response && m.draft}
    <form
      class="space-y-4"
      onsubmit={(e) => {
        e.preventDefault();
        if (m.dirty && !m.invalid) m.confirming = true;
      }}
    >
      <fieldset disabled={m.loading || m.waiting} class="min-w-0 divide-y border-y disabled:opacity-70">
        <section class="space-y-3 py-4">
          <h5 class="font-medium">{t("settingscard.memory_limits")}</h5>
          <div class="grid min-w-0 gap-4 sm:grid-cols-2">
            <MemoryLimit
              name="VRAM"
              bind:value={m.draft.vramGiB}
              detected={m.response.detected?.vramGiB}
              device={m.response.detected?.gpu}
            />
            {#if (m.response.detected?.gpus?.length ?? 0) > 1}
              <div class="min-w-0 space-y-1 text-xs">
                <p class="font-medium">{t("settingscard.detected_gpus")}</p>
                {#each m.response.detected?.gpus ?? [] as gpu (gpu.uuid)}
                  <p title={gpu.uuid} class="flex justify-between gap-2"><span>GPU {gpu.index} · {gpu.name}</span><span>{(gpu.vramMiB / 1024).toFixed(1)} GiB</span></p>
                {/each}
                <p class="border-t pt-1 font-medium">{t("settingscard.total")} {((m.response.detected?.gpus ?? []).reduce((n, gpu) => n + gpu.vramMiB, 0) / 1024).toFixed(1)} GiB</p>
                <p class="text-muted-foreground">{t("settingscard.the_configured_limit_applies_to_each_gpu_a_model_must_fit_on_one_card_")}</p>
              </div>
            {/if}
            <MemoryLimit name="RAM" bind:value={m.draft.ramGiB} detected={m.response.detected?.ramGiB} />
            <p class="text-xs text-muted-foreground sm:col-span-2">{t("settingscard.container_ram_limit")} {(m.response.detected?.ramGiB ?? 0).toFixed(1)} {t("settingscard.gib_detected")} {(m.response.detected?.ramUsedGiB ?? 0).toFixed(1)} {t("settingscard.gib_used_including")} {(m.response.detected?.ramCacheGiB ?? 0).toFixed(1)} {t("settingscard.gib_reclaimable_cache")}</p>
          </div>
        </section>
        <div class="space-y-4 py-4">
          <label class="flex flex-wrap items-center justify-between gap-2">
            {t("settingscard.free_space_margin")}
            <Input
              type="number"
              class="w-24"
              min="0"
              max="100"
              step="any"
              required
              bind:value={m.draft.freeMarginPercent}
            />
          </label>
          {#if m.draft.freeMarginPercent === 0}
            <p role="alert" class="text-xs text-amber-700">{t("settingscard.a_0_free_space_margin_lets_downloads_fill_the_disk")}</p>
          {/if}
          <label class="flex flex-wrap items-center justify-between gap-2">
            {t("settingscard.download_limit_mb_s_0_unlimited")}
            <Input type="number" class="w-28" min="0" max="10000" step="0.1" required bind:value={m.draft.downloadLimitMBps} />
          </label>
          <div class="text-xs text-muted-foreground">{t("settingscard.reserved_free_space_per_detected_mount")}
            {#each (m.response.mounts ?? []).filter((mount) => m.draft!.dirs.some((dir) => dir.path === mount.path || dir.path.startsWith(mount.path.replace(/\/$/, "") + "/"))) as mount (mount.path)}
              <span class="ml-1">{mount.path}: {((mount.totalBytes * m.draft.freeMarginPercent / 100) / 1e9).toFixed(1)} GB</span>
            {/each}
          </div>
          <SettingsDisks bind:dirs={m.draft.dirs} mounts={m.response.mounts ?? []} />
        </div>
      </fieldset>
      {#if m.waiting}
        <p role="status" class="flex items-center gap-2">
          <LoaderCircle class="size-4 shrink-0 animate-spin" />{m.task?.message ? taskMessage(m.task.message) : t("settingscard.waiting_for_settings_update")}
        </p>
        {#if m.routing?.running?.length}<p>{t("settingscard.loaded_models_block_the_reload")} {m.routing.running.join(", ")}</p><Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.unloadAndContinue()}>{t("settingscard.unload_models_and_continue")}</Button>{/if}
      {:else}
        {#if m.invalid}<p class="text-destructive" role="alert">{m.invalid}</p>{/if}
        <div class="flex flex-wrap items-center gap-2">
          {#if m.dirty}<span class="text-xs text-muted-foreground">{t("settingscard.unsaved_changes")}</span>{/if}
          <Button class="ml-auto" variant="outline" disabled={!m.dirty || m.loading} onclick={() => m.discard()}>
            {t("settingscard.discard")}
          </Button>
          <Button type="submit" disabled={!m.dirty || m.loading || !!m.invalid}>{t("settingscard.save")}</Button>
        </div>
      {/if}
    </form>
  {/if}
  {#if !m.response && !m.loading && !m.disabled}
    <p class="text-muted-foreground">{t("settingscard.sign_in_to_see")}</p>
  {/if}
  {#if !m.login && (m.scope === "settings" || !m.routing)}<Message />{/if}
</section>
</div>
{#if m.routing && m.routingDraft}
  <ModelsCard {m} />
  <RouterCard {m} />
{/if}
</div>
<StoragePanel {m} />
{#if m.response}<ConfigBackups {m} />{/if}
{#if m.response && m.draft}
  <section class="min-w-0 space-y-3 rounded-lg border p-4 text-sm" aria-label={t("settingscard.advanced_model_manager_settings")}>
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settingscard.advanced")}</h4>
    <fieldset disabled={m.loading || m.waiting} class="space-y-4 disabled:opacity-70">
      <SettingsTemplates bind:templates={m.draft.templates} groups={m.response.groups ?? []} capacity={m.routing?.use === "capacity"} />
      <label class="grid gap-1.5 border-t pt-3">
        {t("settingscard.allowed_extra_flags")}
        <Input class="font-mono" readonly placeholder={t("settingscard.reasoning_temp")} bind:value={m.draft.flags} />
        <span class="text-xs text-muted-foreground">{t("settingscard.edit_allowed_flags_in_the_configuration_file")}</span>
      </label>
      {#if m.response.startup}<StartupFlags startup={m.response.startup} />{/if}
    </fieldset>
    {#if m.dirty}<p class="text-xs text-muted-foreground">{t("settingscard.save_these_advanced_changes_with_the_model_manager_save_button_above")}</p>{/if}
  </section>
{/if}
{#if m.login}<LoginDialog />{/if}
<Dialog.Root bind:open={m.confirming}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("settingscard.save_model_manager_settings")}</Dialog.Title>
      <Dialog.Description>{t("settingscard.llama_swap_reloads_its_config_when_no_model_is_loaded_a_backup_is_kept")}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (m.confirming = false)}>{t("settingscard.cancel")}</Button>
      <Button disabled={m.loading || m.waiting || !m.dirty || !!m.invalid} onclick={() => m.save()}>
        {t("settingscard.confirm_save")}
      </Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
