<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { ArrowLeft, Download, LoaderCircle, Activity } from "@lucide/svelte";
  import { useManager } from "$lib/managerStore.svelte";
  import { auxiliary, bytes, diskName, hasRoom, usable, type Hit, type Repo } from "$lib/manager";
  import { ggufSuggestions, repoEmptyMessage } from "$lib/repoSuggestions";
  import SourceTags from "../SourceTags.svelte";
  import DiskUsage from "./DiskUsage.svelte";
  import EstimateSettings from "./EstimateSettings.svelte";
  import EstimateCard from "./EstimateCard.svelte";
  const m = useManager();
  let { repo }: { repo: Repo } = $props();
  let choices = $derived(repo.quants?.filter((q) => !q.mmproj) ?? []);
  let visible = $derived(
    choices.filter((q) => (m.showAux || !auxiliary(q.name)) && q.name.toLowerCase().includes(m.filter.toLowerCase())),
  );
  let full = $derived(!hasRoom(m.disk, 0, m.margin));
  let suggestions = $state<Hit[]>([]);
  $effect(() => {
    const current = repo;
    suggestions = [];
    if (current.quants?.length) return;
    let active = true;
    void ggufSuggestions(current.repo, (path) => m.suggestionAPI(path)).then((hits) => {
      if (active) suggestions = hits;
    });
    return () => { active = false; };
  });
  import Why from "./Why.svelte";
</script>

<div class="space-y-3">
  <div class="flex flex-wrap items-center gap-3">
    <Button
      variant="outline"
      size="sm"
      disabled={m.loading}
      onclick={() => {
        m.repo = undefined;
        m.error = "";
      }}
    >
      <ArrowLeft />{t("repopanel.back")}
    </Button>
    <h4 class="pb-0 text-sm font-semibold wrap-anywhere">{repo.repo}</h4>
  </div>
  {#if repo.tags?.length}<SourceTags tags={repo.tags} />{/if}
  <DiskUsage picker />
  <EstimateSettings />
  <ListCard label={t("modelmanager.quants")} count={visible.length} height="40dvh" fill>
    {#snippet controls()}
      <Input
        class="min-w-44 flex-1"
        placeholder={t("repopanel.filter_quantizations")}
        aria-label={t("repopanel.filter_quantizations")}
        bind:value={m.filter}
      />
      {#if choices.some((q) => auxiliary(q.name))}
        <Button size="sm" variant="outline" aria-pressed={m.showAux} onclick={() => (m.showAux = !m.showAux)}>
          {m.showAux ? t("repopanel.hide") : t("repopanel.show")} {t("repopanel.mtp_and_dflash_files")}
        </Button>
      {/if}
    {/snippet}
    {#each visible as q (q.name)}
      {@const estimate = m.estimates[m.estimateKey(q.name)]}
      {@const size = q.size + (m.projection?.size ?? 0)}
      {@const count = q.files.length + (m.projection?.files.length ?? 0)}
      <div class="space-y-2 px-3 py-2">
        <div class="flex flex-wrap items-center gap-3">
          <div class="w-full sm:min-w-40 sm:flex-1">
            <div class="font-medium wrap-anywhere">{q.name} {auxiliary(q.name) ? t("repopanel.auxiliary") : ""}</div>
            <span class="text-xs text-muted-foreground">{bytes(size)} · {t(count === 1 ? "storagepanel.file_count" : "storagepanel.files_count", { count })}</span>
          </div>
          <Why why={m.invalid ? t("repopanel.fix_the_context_value_first") : ""}>
            <Button size="sm" variant="outline" disabled={m.loading || m.invalid} onclick={() => m.estimate(q.name)}>
              {#if m.estimating === q.name}<LoaderCircle class="animate-spin" />{t("repopanel.estimating")}{:else}<Activity />{t("repopanel.estimate")}{/if}
            </Button>
          </Why>
          <Why why={full ? t("repopanel.this_disk_is_already_below_its_free_space_margin_pick_another_disk") : ""}>
            <Button size="sm" disabled={m.loading || full} onclick={() => m.download(q.name)}>
              <Download />{full ? t("repopanel.no_space") : t("repopanel.download")}
            </Button>
          </Why>
        </div>
        {#if m.disk && !hasRoom(m.disk, size, m.margin)}
          {@const other = m.disks.find((d) => d.id !== m.dir && hasRoom(d, size, m.margin))}
          <p class="flex flex-wrap items-center gap-2 text-xs text-amber-700 dark:text-amber-400">
            {t("repopanel.does_not_fit_on")} {diskName(m.disk)}{t("repopanel.needs")} {bytes(size)}, {bytes(usable(m.disk, m.margin))} {t("repopanel.usable")}{m.margin
              ? t("repopanel.kept_free", { margin: m.margin })
              : ""}.
            {#if !full}{t("repopanel.only_a_partial_download_already_on_this_disk_can_still_finish")}{/if}
            {#if other}
              <Button size="sm" variant="outline" onclick={() => (m.dir = other.id)}>{t("repopanel.use")} {diskName(other)}</Button>
            {/if}
          </p>
        {/if}
        {#if estimate}<EstimateCard {estimate} />{/if}
      </div>
    {:else}
      <div class="space-y-2 p-4">
        <p>{repoEmptyMessage(repo, m.filter)}</p>
        {#if repo.quants?.length && m.filter}
          <Button size="sm" variant="outline" onclick={() => (m.filter = "")}>{t("repopanel.clear_filter")}</Button>
        {/if}
        {#if suggestions.length}
          <p>{t("repopanel.gguf_repositories_for_this_model")}</p>
          {#each suggestions as hit (hit.id)}
            <button class="block text-left underline" disabled={m.loading} onclick={() => m.search(hit.id)}>{hit.id}</button>
          {/each}
        {/if}
      </div>
    {/each}
  </ListCard>
</div>
