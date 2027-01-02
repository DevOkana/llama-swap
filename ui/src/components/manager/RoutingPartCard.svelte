<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import type { Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import SettingsActions from "./SettingsActions.svelte";
  let {
    m,
    part,
    title,
    confirm,
    children,
  }: {
    m: SettingsStore;
    part: "models" | "router";
    title: string;
    confirm: string;
    children: Snippet;
  } = $props();
</script>

<section class="min-w-0 text-sm" aria-label={title}>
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
    <SettingsActions {m} {part} />
  </form>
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
