<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { Switch } from "$lib/components/ui/switch";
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
    <div class="flex items-start justify-between gap-4">
      <div class="space-y-1">
        <label for="load-with-both-switch" class="text-sm">{t("modeleditor.load_with_both")}</label>
        <p class="text-xs text-muted-foreground">{t("modeleditor.load_with_both_hint")}</p>
      </div>
      <Switch id="load-with-both-switch" class="mt-0.5" disabled={disabled || !picked.length} checked={draft.loadWithBoth === "true"} onCheckedChange={(on) => (draft.loadWithBoth = String(on))} />
    </div>
  {:else}
    <p class="text-xs text-muted-foreground">{t("modeleditor.load_with_no_others")}</p>
  {/if}
</fieldset>
