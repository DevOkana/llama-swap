<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { taskMessage } from "$lib/taskText";
  import type { Snippet } from "svelte";
  import { LoaderCircle } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import Message from "./Message.svelte";
  let {
    m,
    part,
    title,
    confirm,
    children,
    wide = false,
  }: {
    m: SettingsStore;
    part: "models" | "router";
    title: string;
    confirm: string;
    children: Snippet;
    wide?: boolean;
  } = $props();
  const id = $derived("manager-" + part + "-title");
</script>

<section class={["min-w-0 space-y-3 rounded-lg border p-4 text-sm", wide && "xl:col-span-2"]} aria-labelledby={id}>
  <h4 {id} class="text-sm font-semibold text-muted-foreground">{title}</h4>
  <form
    class="space-y-3"
    onsubmit={(e) => {
      e.preventDefault();
      if (m.dirtyPart[part] && !m.invalidPart[part]) m.confirmingPart = part;
    }}
  >
    <fieldset disabled={m.loading || m.waiting} class="min-w-0 space-y-4 disabled:opacity-70">
      {@render children()}
    </fieldset>
    {#if m.waiting && m.scope === part}
      <div role="status" class="space-y-2">
        <p class="flex items-center gap-2"><LoaderCircle class="size-4 shrink-0 animate-spin" />{m.task?.message ? taskMessage(m.task.message) : t("routingpartcard.waiting_for_the_config_update")}</p>
        {#if m.routing?.running?.length}
          <p>{t("routingpartcard.loaded_models_block_the_reload")} {m.routing.running.join(", ")}</p>
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.unloadAndContinue()}>{t("routingpartcard.unload_models_and_continue")}</Button>
        {/if}
      </div>
    {:else}
      {#if m.invalidPart[part]}<p class="text-destructive" role="alert">{m.invalidPart[part]}</p>{/if}
      <div class="flex flex-wrap items-center gap-2">
        {#if m.dirtyPart[part]}<span class="text-xs text-muted-foreground">{t("routingpartcard.unsaved_changes")}</span>{/if}
        <Button
          class="ml-auto"
          size="sm"
          variant="outline"
          disabled={!m.dirtyPart[part] || m.loading}
          onclick={() => m.discardPart(part)}>{t("routingpartcard.discard")}</Button
        >
        <Button size="sm" type="submit" disabled={!m.dirtyPart[part] || m.loading || !!m.invalidPart[part] || m.waiting}
          >{t("routingpartcard.save")}</Button
        >
      </div>
    {/if}
  </form>
  {#if m.scope === part}<Message />{/if}
</section>
<Dialog.Root bind:open={() => m.confirmingPart === part, (open) => (m.confirmingPart = open ? part : "")}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("routingpartcard.save")} {title.toLowerCase()}?</Dialog.Title>
      <Dialog.Description>
        {#if part === "router" && m.routing?.placement && m.routingDraft?.use === "group"}
          {t("routingpartcard.this_disables_automatic_fulcro_gpu_placement_its_configuration_stays_i")}
        {:else}{confirm}{/if}
        {t("routingpartcard.llama_swap_reloads_its_config_when_no_model_is_loaded_a_backup_is_kept")}
      </Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (m.confirmingPart = "")}>{t("routingpartcard.cancel")}</Button>
      <Button disabled={m.loading || m.waiting || !m.dirtyPart[part] || !!m.invalidPart[part]} onclick={() => m.savePart(part)}
        >{t("routingpartcard.confirm_save")}</Button
      >
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
