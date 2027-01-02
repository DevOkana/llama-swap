<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Search, LoaderCircle, Download } from "@lucide/svelte";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
</script>

<form
  class="mb-4 flex flex-wrap gap-2"
  onsubmit={(e) => {
    e.preventDefault();
    m.search();
  }}
>
  <Input
    class="min-w-44 flex-1"
    aria-label={t("searchpanel.search_hugging_face")}
    placeholder={t("searchpanel.model_name_owner_repo_or_hugging_face_url")}
    bind:value={m.query}
  />
  <select class="h-9 rounded-md border border-input bg-background px-3" aria-label={t("searchpanel.sort_by")} bind:value={m.sort}>
    <option value="downloads">{t("searchpanel.most_downloaded")}</option><option value="lastModified">{t("searchpanel.recently_updated")}</option><option
      value="likes"
    >
      {t("searchpanel.most_liked")}
    </option>
  </select>
  <Button type="submit" disabled={m.loading}>
    {#if m.loading}<LoaderCircle class="animate-spin" />{:else}<Search />{/if}{t("searchpanel.search")}
  </Button>
</form>
{#if m.hits?.length}
  <ListCard label={t("modelmanager.results")} count={m.hits.length} height="60dvh" fill>
    {#each m.hits as hit (hit.id)}
      <button
        class="flex w-full flex-wrap items-center justify-between gap-2 px-3 py-2 text-left hover:bg-muted/60"
        disabled={m.loading}
        onclick={() => m.search(hit.id)}
      >
        <span class="font-medium wrap-anywhere">{hit.id}</span>
        <span class="flex items-center gap-2 text-xs text-muted-foreground">
          <Download class="size-3.5" />{hit.downloads.toLocaleString(intlLocale())} {t("searchpanel.downloads")} {hit.likes.toLocaleString(intlLocale())} {t("searchpanel.likes")}
        </span>
      </button>
    {/each}
  </ListCard>
{:else}
  <div class="rounded-lg border border-dashed p-8 text-center text-muted-foreground">
    <Search class="mx-auto mb-3 size-6" />
    {m.hits
      ? t("searchpanel.no_results_try_a_different_model_name")
      : t("searchpanel.search_gguf_repositories_to_compare_file_sizes_and_estimate_memory_before_d")}
  </div>
{/if}
