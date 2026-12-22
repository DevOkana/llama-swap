<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import type { ChatHistory } from "../../stores/chatHistory";

  /** The history controls for one chat page: how many to keep, and clearing. */
  let {
    history,
    disabled = false,
    onCleared,
  }: {
    history: ChatHistory<any>;
    disabled?: boolean;
    /** Called after everything was erased. */
    onCleared?: () => void;
  } = $props();

  // The history instance is created once per page and never swapped.
  // svelte-ignore state_referenced_locally
  const limit = history.limit;
  // svelte-ignore state_referenced_locally
  const available = history.available;
  // svelte-ignore state_referenced_locally
  const saveError = history.saveError;

  let confirming = $state(false);

  function onInput(event: Event) {
    const raw = (event.target as HTMLInputElement).value;
    if (raw === "") return;
    void history.setLimit(Number(raw));
  }

  async function clear() {
    confirming = false;
    await history.clear();
    onCleared?.();
  }
</script>

<div class="space-y-4">
  <div>
    <Label class="mb-1" for="history-limit">{t("historysettings.conversations_to_keep")}</Label>
    <Input id="history-limit" type="number" min="0" max="100" step="1" value={$limit} oninput={onInput} />
    <p class="text-muted-foreground mt-1 text-xs">
      {t("historysettings.label_1_keeps_the_last_conversation_0_saves_nothing_so_every_visit_starts_a_")}
    </p>
  </div>

  {#if !$available}
    <p class="text-destructive text-xs">{t("historysettings.this_browser_does_not_allow_storing_history_so_nothing_is_saved")}</p>
  {:else if $saveError}
    <p class="text-destructive text-xs">{t("historysettings.the_last_conversation_did_not_fit_in_browser_storage_and_was_not_saved")}</p>
  {/if}

  <div class="flex items-center gap-2">
    {#if confirming}
      <Button variant="destructive" onclick={clear}>{t("historysettings.erase_all_history")}</Button>
      <Button variant="outline" onclick={() => (confirming = false)}>{t("historysettings.cancel")}</Button>
    {:else}
      <Button variant="outline" {disabled} onclick={() => (confirming = true)}>{t("historysettings.clear_history")}</Button>
    {/if}
  </div>
</div>
