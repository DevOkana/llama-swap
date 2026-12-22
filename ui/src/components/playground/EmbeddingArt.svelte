<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import type { EmbeddingArtwork } from "../../lib/embeddingThemes";
  import { persistentStore } from "../../stores/persistent";
  import EmbeddingArtCanvas from "./EmbeddingArtCanvas.svelte";

  // three.js is large, so only load it once someone opens this view.
  const pictures = $derived({
    bouquet: { label: t("embeddingart.bouquet"), load: () => import("../../lib/embeddingBouquetScene") },
    forest: { label: t("embeddingart.forest"), load: () => import("../../lib/embeddingForestScene") },
    city: { label: t("embeddingart.city"), load: () => import("../../lib/embeddingCityScene") },
  });
  type Picture = keyof typeof pictures;

  let { artwork, hasComparison, split, loading, comparisonLoading }: {
    artwork?: () => Promise<EmbeddingArtwork>;
    hasComparison: boolean;
    split: boolean;
    loading: boolean;
    comparisonLoading: boolean;
  } = $props();

  const helpId = $props.id();
  const pictureStore = persistentStore<Picture>("playground-embeddings-picture", "bouquet");
  let picture = $derived(Object.hasOwn(pictures, $pictureStore) ? $pictureStore : "bouquet");
</script>

<div class="relative grid min-h-72 flex-1 gap-2 {split ? 'grid-cols-2' : 'grid-cols-1'}">
  <EmbeddingArtCanvas
    {artwork}
    {picture}
    {helpId}
    load={pictures[picture].load}
    label={split ? "Embedding A" : undefined}
    placeholder={loading ? t("embeddingart.embedding") : t("embeddingart.embed_text_to_visualize_it")}
  />
  {#if split}
    <EmbeddingArtCanvas
      artwork={hasComparison ? artwork : undefined}
      comparison
      {picture}
      {helpId}
      load={pictures[picture].load}
      label={t("embeddingart.embedding_b")}
      placeholder={comparisonLoading ? t("embeddingart.embedding") : t("embeddingart.embed_a_second_text_to_compare")}
    />
  {/if}
  {#if artwork}
    <div class="absolute top-2 left-2 z-10">
      <Select.Root type="single" value={picture} onValueChange={(v) => v && pictureStore.set(v as Picture)}>
        <Select.Trigger class="bg-background/80 dark:bg-background/80 h-8 w-32" aria-label={t("embeddingart.visualization_style")}>
          {pictures[picture].label}
        </Select.Trigger>
        <Select.Content>
          {#each Object.entries(pictures) as [value, { label }] (value)}
            <Select.Item {value}>{label}</Select.Item>
          {/each}
        </Select.Content>
      </Select.Root>
    </div>
  {/if}
</div>
{#if artwork}
  <div id={helpId} class="text-muted-foreground pt-2 text-center text-xs">
    {t("embeddingart.rotate_with_drag_or_arrow_keys_zoom_with_scroll_pinch_or")}
  </div>
{/if}
