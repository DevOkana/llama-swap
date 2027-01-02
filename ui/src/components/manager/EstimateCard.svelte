<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { memoryParts, type Estimate, type SplitPlan } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
  let { estimate: e, split }: { estimate: Estimate; split?: SplitPlan } = $props();
  let parts = $derived(memoryParts(e));
  const fits = $derived({ ok: t("estimatecard.fits"), tight: t("estimatecard.tight"), no: t("estimatecard.does_not_fit") });
  const gib = (n: number) =>
    n.toLocaleString(intlLocale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " GiB";
</script>

{#snippet meter(title: string, n: number, max: number)}
  <div class="min-w-40 flex-1">
    <div class="flex justify-between gap-2"><strong>{title}</strong><span>{gib(n)} / {max > 0 ? gib(max) : t("estimatecard.unknown_capacity")}</span></div>
    {#if max > 0}
    <div class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-muted">
      <div
        class="h-full {n > max ? 'bg-destructive' : n > max * 0.9 ? 'bg-amber-500' : 'bg-emerald-500'}"
        style:width={Math.min(100, (n / max) * 100) + "%"}
      ></div>
    </div>
    {/if}
  </div>
{/snippet}
{#snippet allocation(row: { weights: number; kv: number; projector: number }, cpu: boolean)}
  <dt class="font-semibold">{cpu ? "RAM" : "VRAM"}</dt>
  <dd>
    {t("estimatecard.weights")} {gib(row.weights)}{cpu ? (e.cpuMapped ? t("estimatecard.memory_mapped") : t("estimatecard.in_ram")) : ""} · KV {gib(row.kv)}
    {#if row.projector > 0}
      {t("estimatecard.projector")} {gib(row.projector)}{/if}
    {#if cpu && parts.hostCopy > 0}
      {t("estimatecard.copy_of_gpu_tables")} {gib(parts.hostCopy)}{/if}
    {#if cpu}
      {t("estimatecard.runtime")} {gib(parts.runtime)}{:else}
      {t("estimatecard.compute_buffer")} {gib(parts.gpu.compute)}{/if}
  </dd>
{/snippet}
<section aria-label={t("estimatecard.memory_estimate")} class="space-y-3 rounded-md bg-muted/40 p-3 text-xs wrap-anywhere">
  <div class="flex flex-wrap items-center gap-4">
    <strong
      class={e.fit === "ok"
        ? "text-emerald-700 dark:text-emerald-400"
        : e.fit === "tight"
          ? "text-amber-700 dark:text-amber-400"
          : "text-destructive"}
    >
      {fits[e.fit]}
    </strong>
    {#if m.status}
      {#if split}
        {@render meter(t("estimatecard.vram_of_both_gpus"), e.vramGiB, split.gpus.reduce((sum, gpu) => sum + gpu.usableMiB, 0) / 1024)}
      {:else}
        {@render meter(t("estimatecard.vram_per_gpu"), e.vramGiB, m.status.vramGiB)}
      {/if}
      {@render meter("RAM", e.ramGiB, m.status.ramGiB)}
    {/if}
  </div>
  {#if !split}<p class="text-muted-foreground">{t("estimatecard.vram_fit_is_compared_against_one_gpu_not_the_combined_memory_of_all_ca")}</p>{/if}
  <div>
    {e.arch} · {gib(e.weightsGiB)} {t("estimatecard.of_weights")} {e.gpuLayers}/{e.layers} {t("estimatecard.layers_on_gpu")} {e.ctx.toLocaleString(intlLocale())} tokens ·
    {e.kvType}
  </div>
  {#if e.trainCtx > 0}
    <p>{t("estimatecard.gguf_training_context")} {e.trainCtx.toLocaleString(intlLocale())} {t("estimatecard.tokens_memory_use_above_is_for")} {e.ctx.toLocaleString(intlLocale())} tokens.</p>
  {/if}
  <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2">
    {@render allocation(parts.gpu, false)}
    {@render allocation(parts.cpu, true)}
    <dd class="col-start-2 -mt-1 text-muted-foreground">
      {t("estimatecard.runtime_memory_stays_on_the_host_input_tables_and_the_kv_cache_follow_")}
    </dd>
    {#if parts.lazy > 0}
      <dt class="font-semibold">{t("estimatecard.disk")}</dt>
      <dd>{t("estimatecard.per_layer_embeddings")} {gib(parts.lazy)}{t("estimatecard.read_on_demand_the_pages_it_caches_use_some_ram_while_needed")}</dd>
    {/if}
  </dl>
  {#if e.cpuTensors?.length}
    <details>
      <summary class="cursor-pointer font-medium">{t("estimatecard.tensors_in_ram")}{e.cpuTensors.length})</summary>
      <ul class="mt-1 max-h-44 overflow-y-auto font-mono">
        {#each e.cpuTensors as tensor}<li>{tensor}</li>{/each}
      </ul>
    </details>
  {/if}
  <p class="text-muted-foreground">
    {t("estimatecard.placement_from_template")} {m.template}: <code>{e.placement?.join(" · ") || t("estimatecard.no_placement_flags_reported")}</code>
  </p>
  {#each e.reasons ?? [] as reason}<p>{reason}</p>{/each}
</section>
