<script lang="ts">
  import ScrollRegion from "./ScrollRegion.svelte";
  import ListCard from "./ListCard.svelte";
  import { gpuName } from "$lib/gpuNames";
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { secondCopyLabel } from "$lib/managerRouting";
  import { onMount } from "svelte";
  import { tick } from "svelte";
  import { TriangleAlert } from "@lucide/svelte";
  import { Input } from "$lib/components/ui/input";
  import { Button } from "$lib/components/ui/button";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import { useManager, type ManagerStore } from "$lib/managerStore.svelte";
  import { placement } from "$lib/modelEditor";
  import RoutingPartCard from "./RoutingPartCard.svelte";
  import SettingsSearch from "./SettingsSearch.svelte";
  let query = $state("");
  let { m }: { m: SettingsStore } = $props();
  const filter = $derived((m.routingDraft?.rows.length ?? 0) > 8 ? query.trim().toLowerCase() : "");
  const rows = $derived(m.routingDraft?.rows.filter((row) => row.id.toLowerCase().includes(filter)) ?? []);
  // The Settings page renders this card without the Model Manager context;
  // there the suggested value is shown instead of the edit shortcut.
  const manager: ManagerStore | undefined = (() => {
    try {
      return useManager();
    } catch {
      return undefined;
    }
  })();
  onMount(() => m.startPlacementRuntimePolling());
  const modes = $derived([
    { value: "group", label: t("routercard.groups"), help: t("routercard.the_groups_decide_which_models_unload_each_other") },
    { value: "capacity", label: t("routercard.capacity"), help: t("routercard.models_stay_loaded_together_while_their_memory_fits") },
  ]);
  async function revealCapacity(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    if (input.value !== "capacity") return;
    await tick();
    // Only scroll the settings pane. Scrolling its ancestors can hide the app header.
    const pane = input.closest('[role="region"]');
    const card = input.closest("section");
    if (pane && card) pane.scrollBy({ top: card.getBoundingClientRect().top - pane.getBoundingClientRect().top - 12 });
  }
  const mib = (n: number) => n.toLocaleString(intlLocale()) + " MiB";
  const declarationMismatch = (declared: number | undefined, estimate: number) =>
    declared != null && estimate > 0 && Math.abs(declared - estimate) / estimate > 0.15;
  const from = (r: { estimated: boolean; estimate: string; fallback: boolean; vram: number }, pool: number) =>
    r.estimated ? t("routercard.estimate") + " · " + r.estimate : r.fallback && r.vram === pool ? t("routercard.whole_pool_reserved") : t("routercard.manual_reservation");
</script>

<RoutingPartCard
  {m}
  part="router"
  title={t("routercard.router")}
  confirm={t("routercard.the_router_choice_is_written_to_the_config")}
>
  {#if m.routingDraft}
    {@const d = m.routingDraft}
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
      <div class="inline-flex rounded-md border p-0.5" role="radiogroup" aria-label={t("routercard.router")}>
        {#each modes as mode (mode.value)}
          <label
            class="relative cursor-pointer rounded has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring px-3 py-1 text-xs has-[:checked]:bg-primary has-[:checked]:text-primary-foreground"
            title={mode.help}
          >
            <input
              class="sr-only"
              type="radio"
              name="manager-router"
              value={mode.value}
              bind:group={d.use}
              onchange={revealCapacity}
            />{mode.value === "capacity" && d.placement ? t("routercard.automatic_fulcro") : mode.label}
          </label>
        {/each}
      </div>
      <p class="text-xs text-muted-foreground">{modes.find((x) => x.value === d.use)?.help}</p>
    </div>
    {#if d.use === "capacity"}
      {#if d.placement}
        <section class="space-y-3 rounded-md border p-3" aria-label={t("routercard.automatic_fulcro_gpu_placement")}>
          <h5 class="pb-0 font-medium">{t("routercard.automatic_fulcro")}</h5>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={d.placement.checkHostMemory} />
            {t("routercard.check_host_memory")}
          </label>
          <p class="text-xs text-muted-foreground">{t("routercard.capacity_is_per_gpu_a_complete_model_must_fit_on_one_card_the_combined")}</p>
          <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,20rem),1fr))]">
            {#each d.placement.gpus as budget (budget.uuid)}
              {@const detected = d.detectedGPUs.find((gpu) => gpu.uuid === budget.uuid)}
              {@const actual = m.placementRuntime?.gpus?.find((gpu) => gpu.uuid === budget.uuid)}
              {@const externalMiB = actual?.externalBytes != null ? Math.ceil(actual.externalBytes / 1048576) : budget.externalMiB}
              {@const loaded = m.placementRuntime?.instances?.filter((instance) => instance.gpus.includes(budget.uuid)) ?? []}
              <div class="rounded border p-2 text-xs" title={budget.uuid}>
                <strong>{detected ? `GPU ${detected.index}` : gpuName(budget.uuid, d.placement.gpus)}{detected ? ` · ${detected.name}` : ""}</strong>
                <p>{t("routercard.capacity")} {budget.capacityAuto ? t("routercard.auto_driver", { value: mib(budget.capacityMiB) }) : mib(budget.capacityMiB)} {t("routercard.margin")} {mib(budget.marginMiB)} {t("routercard.external")} {mib(externalMiB)}</p>
                <p>{t("routercard.usable")} {mib(Math.max(0, budget.capacityMiB - budget.marginMiB - externalMiB))}</p>
                <p>{t("routercard.measured_use")} {actual?.usedBytes != null ? mib(Math.ceil(actual.usedBytes / 1048576)) : t("routercard.unavailable_alt")}</p>
                {#if actual?.unavailableReason}<p role="status" class="text-destructive">{t("routercard.unavailable")} {actual.unavailableReason}</p>{/if}
                {#if actual?.memoryFresh === false && actual.unavailableReason}<p role="status" class="text-destructive">{t("routercard.driver_memory_sample_is_stale_or_unavailable_new_loads_are_blocked")}</p>{/if}
                {#if loaded.length > 4}
                  <ScrollRegion label={t("routercard.loaded_models")} height="20dvh" rowsClass="text-muted-foreground">
                    {t("routercard.loaded_models")} {loaded.map((instance) => instance.model).join(", ")}
                  </ScrollRegion>
                {:else}
                  <p class="text-muted-foreground">{t("routercard.loaded_models")} {loaded.length ? loaded.map((instance) => instance.model).join(", ") : t("routercard.none_reported")}</p>
                {/if}
              </div>
            {/each}
          </div>
          <ListCard label={t("modelscard.models")} count={rows.length} height="45dvh" fill rowsClass="@container @lg:scroll-pt-12">
            {#snippet controls()}{#if d.rows.length > 8}<SettingsSearch bind:query />{/if}{/snippet}
            <table class="block w-full text-left text-xs @lg:table">
              <thead class="sticky top-0 z-1 hidden bg-background whitespace-nowrap text-muted-foreground @lg:table-header-group [&_th]:px-2"><tr><th class="py-1">{t("routercard.model")}</th><th>{t("routercard.singlemib")}</th><th>{t("routercard.estimate")}</th><th>{t("routercard.second_copy")}</th></tr></thead>
              <tbody class="block divide-y @lg:table-row-group [&_td]:px-2 [&_td]:py-1">
                {#each rows as row (row.id)}
                  <tr class="grid grid-cols-3 @lg:table-row">
                    <td class="col-span-3 font-mono wrap-anywhere">{row.id}
                      {#if row.estimated && declarationMismatch(row.placementSingleMiB, row.vram)}
                        <div role="status" class="mt-1 max-w-lg whitespace-normal rounded border border-amber-500/40 bg-amber-500/5 p-2 font-sans text-amber-800 dark:text-amber-200">
                          {t("routercard.declared_memory_differs_from_the_estimate_by_more_than_15")}
                          {#if row.suggestedSingleMiB}{#if manager}{@const mm = manager}<Button class="mt-1" size="sm" variant="outline" disabled={mm.loading} onclick={async () => { await mm.edit(row.id); if (mm.editor) mm.editor.values[placement.single] = String(row.suggestedSingleMiB); }}>{t("routercard.use_suggested_value")}{mib(row.suggestedSingleMiB)})</Button>{:else}<p class="mt-1 text-xs text-muted-foreground">{t("routercard.suggested")} {mib(row.suggestedSingleMiB)}</p>{/if}{/if}
                        </div>
                      {/if}
                      {#if row.suggestedSplit || row.splitNote}
                        <div role="status" class="mt-1 max-w-lg whitespace-normal rounded border p-2 font-sans">
                          {#if row.suggestedSplit}
                            {@const split = row.suggestedSplit}
                            {t("routercard.fits_divided", { parts: split.gpus.map((gpu) => `${gpuName(gpu.uuid, d.detectedGPUs)}: ${mib(gpu.reserveMiB)}`).join(" · ") })}
                            {#if manager}{@const mm = manager}<Button class="mt-1" size="sm" variant="outline" disabled={mm.loading} onclick={async () => { await mm.edit(row.id); for (const gpu of split.gpus) if (mm.editor) mm.editor.values[placement.split + gpu.uuid] = String(gpu.reserveMiB); }}>{t("routercard.review_division")}</Button>{/if}
                          {:else}{t("routercard.does_not_fit_on_any_gpu")} {row.splitNote}{/if}
                        </div>
                      {/if}
                    </td>
                    <td><span class="block font-sans text-muted-foreground @lg:hidden">{t("routercard.singlemib")}</span>{row.placementSingleMiB ? mib(row.placementSingleMiB) : t("routercard.not_set")}</td>
                    <td><span class="block font-sans text-muted-foreground @lg:hidden">{t("routercard.estimate")}</span>{row.estimated ? mib(row.vram) : t("routercard.unavailable_alt")}</td>
                    <td><span class="block font-sans text-muted-foreground @lg:hidden">{t("routercard.second_copy")}</span>{secondCopyLabel(row, m.placementRuntime)}
                      {#if manager}{@const mm = manager}<Button size="sm" variant="outline" disabled={mm.loading} onclick={() => mm.edit(row.id)}>{t("routercard.edit_model")}</Button>{/if}
                    </td>
                  </tr>
                {:else}<tr><td colspan="4" class="py-2 text-muted-foreground">{t(filter ? "settings.no_matches" : "routercard.no_models_configured")}</td></tr>{/each}
              </tbody>
            </table>
          </ListCard>
        </section>
      {:else}
      <div role="note" class="space-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/5 p-3 text-xs">
        <p class="flex items-center gap-1.5 font-medium"><TriangleAlert class="size-4 text-amber-500" />{t("routercard.what_changes")}</p>
        <ul class="list-disc space-y-1 pl-5 text-muted-foreground">
          <li>{t("routercard.groups_stop_applying_a_model_unloads_when_another_one_needs_its_memory")}</li>
          <li>{t("routercard.llama_swap_does_not_measure_memory_it_uses_the_sizes_below_if_one_is_t")}</li>
          <li>{t("routercard.a_request_that_needs_memory_waits_until_the_models_it_unloads_finish_t")}</li>
          <li>{t("routercard.after_a_config_reload_the_old_and_new_processes_overlap_for_a_moment")}</li>
        </ul>
      </div>
      <p class="text-xs">
        GPU: <strong>{mib(d.pools.vram)}</strong>{#if d.usesRam}, RAM: <strong>{mib(d.pools.ram)}</strong>{/if}
        <span class="text-muted-foreground">{t("routercard.settings_model_manager_limits")}</span>
      </p>
      <p class="text-xs text-muted-foreground">
        {t("routercard.capacity_reserves_memory_for_scheduling_runtime_memory_stays_in_ram_ev")}
      </p>
      <ListCard label={t("modelscard.models")} count={rows.length} height="45dvh" fill rowsClass="@container scroll-pt-12">
        {#snippet controls()}{#if d.rows.length > 8}<SettingsSearch bind:query />{/if}{/snippet}
        <table class="w-full text-left text-xs">
          <thead class="sticky top-0 z-1 bg-background text-muted-foreground">
            <tr>
              <th class="py-1 font-normal">{t("routercard.model")}</th>
              <th class="px-2 font-normal">VRAM</th>
              {#if d.usesRam}<th class="px-2 font-normal">RAM</th>{/if}
              <th class="hidden px-2 font-normal @lg:table-cell">{t("routercard.from")}</th>
            </tr>
          </thead>
          <tbody class="divide-y [&_td]:py-1">
            {#each rows as row (row.id)}
              <tr>
                <td class="wrap-anywhere">
                  <span class="font-mono">{row.id}</span>
                  {#if row.files?.length}
                    <details class="mt-1 text-muted-foreground">
                      <summary class="cursor-pointer">{t("routercard.model_asset_set")} {mib(row.assetBytes ?? 0)}</summary>
                      <ul class="mt-1 space-y-1">{#each row.files as file (file)}<li class="break-all font-mono">{file}</li>{/each}</ul>
                      <p>{t("routercard.memory_is_manual_for_this_model_type")}</p>
                    </details>
                  {/if}
                  {#if row.lazyMiB}
                    <div class="text-muted-foreground">{mib(row.lazyMiB)} {t("routercard.on_demand_from_disk")}</div>
                  {/if}
                  {#if row.suggestion}
                    <details class="mt-1 text-muted-foreground">
                      <summary class="cursor-pointer">{t("routercard.gpu_first_preview")}</summary>
                      <p>VRAM {mib(row.suggestion.vram)} · RAM {mib(row.suggestion.ram)} {t("routercard.label_5_reserve")}</p>
                      <code>{row.suggestion.flags}</code>
                      <p>{t("routercard.requires_a_launch_command_change_saving_the_router_keeps_the_current_c")}</p>
                    </details>
                  {/if}
                </td>
                <td class="px-2 tabular-nums">
                  {#if row.estimated}{mib(row.vram)}{:else}
                    <Input
                      class="h-7 w-20 text-xs @lg:w-28"
                      type="number"
                      min="0"
                      step="1"
                      aria-label={t("routercard.vram_for", { model: row.id })}
                      bind:value={row.vram}
                    />
                  {/if}
                </td>
                {#if d.usesRam}<td class="px-2 tabular-nums">
                  {row.estimated || row.ram ? mib(row.ram) : "—"}
                  {#if row.estimated}
                    <span class="hidden text-muted-foreground @xl:block">{mib(row.cpuMiB)} {t("routercard.cpu_weights_kv")}</span>
                  {/if}
                </td>{/if}
                <td class="hidden px-2 whitespace-nowrap text-muted-foreground @lg:table-cell" title={row.estimate}>{from(row, d.pools.vram)}</td>
              </tr>
            {:else}
              <tr><td class="py-3 text-muted-foreground" colspan={d.usesRam ? 4 : 3}>{t(filter ? "settings.no_matches" : "routercard.no_models_configured")}</td></tr>
            {/each}
          </tbody>
        </table>
      </ListCard>
      {/if}
    {/if}
  {/if}
</RoutingPartCard>
