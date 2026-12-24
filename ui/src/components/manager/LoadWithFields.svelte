<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { splitList, toggleInList } from "$lib/modelEditor";
  import { models } from "../../stores/api";

  let { id, draft = $bindable(), disabled = false }: { id: string; draft: Record<string, string>; disabled?: boolean } = $props();

  const picked = $derived(splitList(draft.loadWith));
  const options = $derived([...new Set([...$models.filter((model) => !model.peerID && model.id !== id).map((model) => model.id), ...picked])].sort());
</script>

<fieldset {disabled} class="min-w-0 space-y-3 border-t pt-3">
  <legend class="pr-3 font-semibold">{t("modeleditor.section_load_with")}</legend>
  <p class="text-xs text-muted-foreground">{t("modeleditor.load_with_hint")}</p>
  {#if options.length}
    <div class="flex flex-wrap gap-2" role="group" aria-label={t("modeleditor.section_load_with")}>
      {#each options as option (option)}
        <Button type="button" size="sm" class="h-auto min-h-8 max-w-full whitespace-normal wrap-anywhere" variant={picked.includes(option) ? "default" : "outline"} aria-pressed={picked.includes(option)} onclick={() => (draft.loadWith = toggleInList(draft.loadWith, option))}>{option}</Button>
      {/each}
    </div>
    <p class="text-xs text-muted-foreground">{t("modeleditor.load_with_one_way")}</p>
  {:else}
    <p class="text-xs text-muted-foreground">{t("modeleditor.load_with_no_others")}</p>
  {/if}
</fieldset>
