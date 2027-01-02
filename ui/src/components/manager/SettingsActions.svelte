<script lang="ts">
  import { LoaderCircle } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { t } from "$lib/i18n/index.svelte.js";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import { taskMessage } from "$lib/taskText";
  import ScrollRegion from "./ScrollRegion.svelte";
  import Message from "./Message.svelte";

  let { m, part }: { m: SettingsStore; part: "settings" | "startup" | "models" | "router" } = $props();
  const dirty = $derived(part === "settings" ? m.dirty : part === "startup" ? m.startupDirty : m.dirtyPart[part]);
  const invalid = $derived(part === "settings" ? m.invalid : part === "startup" ? m.startupInvalid : m.invalidPart[part]);
  const refreshError = $derived(m.refreshErrors[m.section]);
  const current = $derived(m.scope === part);
  const waiting = $derived(m.waiting && (current || part === "settings"));
</script>

{#if dirty || invalid || refreshError || waiting || (current && (m.loading || m.error)) || (part === "router" && m.hasGpuError)}
  <div class="sticky bottom-0 z-10 space-y-2 border-t bg-background py-2 pr-16">
    {#if refreshError}<p role="alert" class="text-destructive">{refreshError}</p>{/if}
    {#if current && (m.error || m.notice)}<div class="max-h-24 overflow-auto"><Message /></div>{/if}
    {#if part === "router" && m.placementRuntimeError}<p role="status" class="text-destructive">{t("routercard.could_not_refresh_runtime_gpu_status")} {m.placementRuntimeError}</p>{/if}
    {#if waiting}
      <div role="status" class="space-y-2">
        <p class="flex items-center gap-2">
          <LoaderCircle class="size-4 shrink-0 animate-spin" />
          {m.task?.message ? taskMessage(m.task.message) : t(part === "settings" ? "settingscard.waiting_for_settings_update" : "routingpartcard.waiting_for_the_config_update")}
        </p>
        {#if m.routing?.running?.length}
          <ScrollRegion label={t("routercard.loaded_models")} height="5rem">
            {t("settingscard.loaded_models_block_the_reload")} {m.routing.running.join(", ")}
          </ScrollRegion>
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.unloadAndContinue()}>{t("settingscard.unload_models_and_continue")}</Button>
        {/if}
      </div>
    {:else}
      {#if invalid}<p class="text-destructive" role="alert">{invalid}</p>{/if}
      <div class="flex flex-wrap items-center gap-2">
        {#if dirty}
          <span class="text-xs text-muted-foreground">{part === "settings" ? t("settings.shared_changes") : t("settingscard.unsaved_changes")}</span>
        {/if}
        <Button class="ml-auto" size="sm" variant="outline" disabled={!dirty || m.loading}
          onclick={() => part === "settings" ? m.discard() : part === "startup" ? m.discardStartup() : m.discardPart(part)}>{t("settingscard.discard")}</Button>
        <Button size="sm" type="submit" disabled={!dirty || m.loading || !!invalid || m.waiting}>{t("settingscard.save")}</Button>
      </div>
    {/if}
  </div>
{:else if current && m.notice}
  <div class="sticky bottom-0 bg-background"><Message /></div>
{/if}
