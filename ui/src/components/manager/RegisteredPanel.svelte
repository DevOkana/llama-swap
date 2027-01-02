<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import { Pencil } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { useManager } from "$lib/managerStore.svelte";
  import { groupModelsByClass, modelClassLabels } from "$lib/modelClasses";
  import { models } from "../../stores/api";
  import * as Dialog from "$lib/components/ui/dialog";
  import Message from "./Message.svelte";
  const m = useManager();
  let query = $state("");
  let mergeOpen = $state(false);
  let mergeIDs = $state<string[]>([]);
  let mergeCanonical = $state("");
  const filtered = $derived(m.registered.filter((id) => id.toLowerCase().includes(query.trim().toLowerCase())));
  // Same sections as the Models list. An ID missing from /v1/models (unlisted)
  // has no capability flags and lands in Chat, as it would there.
  const groups = $derived.by(() => {
    const byId = new Map($models.filter((x) => !x.peerID).map((x) => [x.id, x]));
    const items = filtered.map((id) => ({ ...byId.get(id), id }));
    return groupModelsByClass(items).filter((g) => g.models.length > 0);
  });
  function prepareSuggestion(canonical: string, others: string[]) {
    mergeCanonical = canonical;
    mergeIDs = [canonical, ...others];
    m.mergePreview = undefined;
    mergeOpen = true;
    void m.previewMerge(canonical, others);
  }
</script>

<div class="space-y-3">
  <ListCard label={t("modelscard.models")} count={filtered.length} height="62dvh" fill rowsClass="wrap-anywhere scroll-pt-9">
    {#snippet controls()}
      <Input type="search" class="sm:max-w-xs" aria-label={t("registeredpanel.filter_registered_models")} placeholder={t("registeredpanel.filter_by_model_id")} bind:value={query} />
      {#if mergeIDs.length >= 2}
        <Button size="sm" variant="outline" disabled={m.loading} onclick={() => { mergeCanonical = mergeIDs[0]; m.mergePreview = undefined; mergeOpen = true; }}>{t("registeredpanel.unir_registros_compatibles")}{mergeIDs.length})</Button>
      {/if}
    {/snippet}
    {#if m.mergeSuggestions.length}
      <section class="border-b p-3" aria-label={t("registeredpanel.compatible_registrations")}>
        <h5 class="pb-0 text-sm font-medium">{t("registeredpanel.compatible_registrations")}</h5>
        <ul class="mt-2 space-y-2">{#each m.mergeSuggestions as suggestion (`${suggestion.canonical}:${suggestion.others.join(",")}`)}
          <li class="flex flex-wrap items-center justify-between gap-2 text-sm"><span>{suggestion.canonical} + {suggestion.others.join(", ")} {t("registeredpanel.share_compatible_launch_settings")}</span><Button size="sm" variant="outline" disabled={m.loading} onclick={() => prepareSuggestion(suggestion.canonical, suggestion.others)}>{t("registeredpanel.preview_merge")}</Button></li>
        {/each}</ul>
      </section>
    {/if}
    {#each groups as group (group.class)}
      <section>
        <h5 class="sticky top-0 z-10 border-y bg-muted px-3 py-1.5 text-xs font-medium">{t(modelClassLabels[group.class])} ({group.models.length})</h5>
        <div class="divide-y">
          {#each group.models as { id } (id)}
            <div class="flex items-center gap-2 px-3 py-1">
              <input aria-label={t("registeredpanel.select_to_merge", { id })} type="checkbox" checked={mergeIDs.includes(id)} onchange={(event) => { mergeIDs = event.currentTarget.checked ? [...mergeIDs, id] : mergeIDs.filter((selected) => selected !== id); m.mergePreview = undefined; }} />
              <a class="min-w-0 flex-1 font-medium wrap-anywhere hover:underline" href={"#/models/" + encodeURIComponent(id)}>{id}</a>
              {#if m.status?.running?.includes(id)}<span class="text-xs text-muted-foreground">{t("registeredpanel.loaded")}</span>{/if}
              <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.edit(id)}><Pencil />{t("registeredpanel.edit")}</Button>
            </div>
          {/each}
        </div>
      </section>
    {:else}
      <p class="rounded-lg border p-4 text-muted-foreground">{query ? t("registeredpanel.no_matching_models") : t("registeredpanel.no_registered_models")}</p>
    {/each}
  </ListCard>
  <Dialog.Root bind:open={mergeOpen} onOpenChange={(open) => { mergeOpen = open; if (!open) m.mergePreview = undefined; }}>
    <Dialog.Content class="max-h-[90dvh] overflow-auto sm:max-w-2xl">
      <Dialog.Header>
        <Dialog.Title>{t("registeredpanel.unir_registros_compatibles_2")}</Dialog.Title>
        <Dialog.Description>{t("registeredpanel.keep_every_selected_client_name_as_an_alias_of_one_server_process_mode")}</Dialog.Description>
      </Dialog.Header>
      <label class="grid gap-1.5 text-sm">{t("registeredpanel.keep_this_model_name")}
        <select class="h-9 w-full min-w-0 rounded-md border bg-background px-3" bind:value={mergeCanonical} onchange={() => m.mergePreview = undefined}>
          {#each mergeIDs as id}<option value={id}>{id}</option>{/each}
        </select>
      </label>
      <Message />
      {#if m.mergePreview}<pre class="max-h-72 overflow-auto rounded-md border bg-muted p-3 text-xs">{m.mergePreview.diff}</pre>{/if}
      <Dialog.Footer>
        <Button variant="outline" disabled={m.loading} onclick={() => void m.previewMerge(mergeCanonical, mergeIDs.filter((id) => id !== mergeCanonical))}>{t("registeredpanel.preview_merge")}</Button>
        {#if m.mergePreview}<Button disabled={m.loading} onclick={() => void m.applyMerge()}>{t("registeredpanel.apply_merge_when_idle")}</Button>{/if}
        <Button variant="ghost" disabled={m.loading} onclick={() => { mergeOpen = false; m.mergePreview = undefined; }}>{t("registeredpanel.cancel")}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
</div>
