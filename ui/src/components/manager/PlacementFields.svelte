<script lang="ts">
  import { onMount } from "svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import { Input } from "$lib/components/ui/input";
  import { Switch } from "$lib/components/ui/switch";
  import { Button } from "$lib/components/ui/button";
  import { displayValue, fieldChoices, fieldLabel, placement, placementGpus, type EditForm } from "$lib/modelEditor";
  import { fetchManualPlacement, placementStatus } from "../../stores/manualPlacement";

  let { form, draft = $bindable(), disabled = false }: { form: EditForm; draft: Record<string, string>; disabled?: boolean } = $props();

  const copies = $derived(draft[placement.replicas] === "2");
  const splitGpus = $derived(placementGpus(form.values));
  // The server's own list, so a card is picked by name instead of typing its UUID.
  const gpus = $derived($placementStatus?.gpus.map((gpu) => gpu.uuid) ?? splitGpus);
  const picked = $derived((draft[placement.policyGpus] ?? "").split(",").map((id) => id.trim()).filter(Boolean));

  onMount(() => { if (!$placementStatus) void fetchManualPlacement().catch(() => {}); });

  function toggleCopies(on: boolean) {
    const saved = form.values[placement.replicas];
    draft[placement.replicas] = on ? "2" : saved === "2" ? "1" : saved;
  }
  // Set by the switch: an empty limit still counts as on.
  const saving = $derived(placement.saved in draft && draft[placement.saved] !== "0");
  function toggleSaving(on: boolean) {
    const saved = form.values[placement.saved];
    draft[placement.saved] = on ? (saved === "0" ? "" : saved) : "0";
  }
  const early = $derived(placement.early in draft && draft[placement.early] !== "0");
  function toggleEarly(on: boolean) {
    for (const key of [placement.early, placement.earlyWindow]) {
      draft[key] = !on ? "0" : form.values[key] === "0" ? "" : form.values[key];
    }
  }
  function setPolicy(mode: string) {
    draft[placement.policyMode] = mode;
    if (!(placement.policyGpus in draft)) return;
    if (mode === form.values[placement.policyMode]) draft[placement.policyGpus] = form.values[placement.policyGpus];
    else if (mode === "auto") draft[placement.policyGpus] = "";
    else if (mode === "split") draft[placement.policyGpus] = splitGpus.join(",");
  }
  function toggleGpu(uuid: string) {
    const next = picked.includes(uuid) ? picked.filter((id) => id !== uuid) : gpus.filter((id) => id === uuid || picked.includes(id));
    draft[placement.policyGpus] = next.join(",");
  }
  function automaticHint(key: string) {
    if (key === placement.savings) return t("modeleditor.any_positive_measured_saving_load_time_included");
    const setting = form.values[key] === "auto" ? form.replicaSettings?.[key] : undefined;
    const known = setting && setting.source !== "pending";
    if (key === placement.queue) {
      if (!known) return t("modeleditor.auto_open_pending");
      return setting.value === undefined ? t("modeleditor.auto_open_not_worthwhile") : t("modeleditor.auto_open_now", { count: setting.value });
    }
    return t("modeleditor.auto_close");
  }
</script>

{#snippet copyRule(key: string, label: string, manualLabel: string, unit: string)}
  {#if key in form.values}
    {@const manual = draft[key] !== "auto"}
    {@const invalid = manual && !/^(0|[1-9][0-9]*)$/.test(draft[key])}
    <div class="grid gap-1.5 sm:grid-cols-[7rem_1fr] sm:gap-3" role="group" aria-label={fieldLabel(key)}>
      <span class="text-xs sm:pt-2">{label}</span>
      <div class="min-w-0 space-y-1.5">
        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex rounded-md border p-0.5" role="radiogroup" aria-label={fieldLabel(key)}>
            {#each [false, true] as option}
              <label class="relative cursor-pointer rounded px-3 py-1 text-xs has-[:checked]:bg-primary has-[:checked]:text-primary-foreground has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring">
                <input class="sr-only" type="radio" name={key} checked={manual === option}
                  onchange={() => draft[key] = option ? (form.values[key] !== "auto" ? form.values[key] : "") : "auto"} />{option ? manualLabel : t("modeleditor.automatic")}
              </label>
            {/each}
          </div>
          {#if manual}
            <label class="flex items-center gap-2 text-xs">
              <Input class="h-8 w-20 tabular-nums" type="text" inputmode="numeric" aria-label={fieldLabel(key)} aria-invalid={invalid || undefined} bind:value={draft[key]} />
              <span class="text-muted-foreground">{unit}</span>
            </label>
          {/if}
        </div>
        {#if !manual}<p class="text-xs text-muted-foreground">{automaticHint(key)}</p>
        {:else if draft[key] === "0" && key !== placement.savings}<p class="text-xs text-muted-foreground">{t(key === placement.queue ? "modeleditor.zero_uses_estimated_savings" : "modeleditor.zero_inherits_model_idle_timeout").replace(/^[\s·]+/, "")}</p>{/if}
      </div>
    </div>
  {/if}
{/snippet}

{#if placement.replicas in form.values}
  <fieldset {disabled} class="min-w-0 space-y-3 border-t pt-3">
    <legend class="pr-3 font-semibold">{t("modeleditor.section_second_copy")}</legend>
    <div class="flex items-start justify-between gap-4">
      <div class="space-y-1">
        <label for="second-copy-switch" class="text-sm">{t("modeleditor.open_a_second_copy")}</label>
        <p class="text-xs text-muted-foreground">{t("modeleditor.second_copy_needs_empty_gpu")}</p>
      </div>
      <Switch id="second-copy-switch" class="mt-0.5" {disabled} checked={copies} onCheckedChange={toggleCopies} />
    </div>
    {#if copies}
      <div class="space-y-3 rounded-lg bg-muted/40 p-3">
        {@render copyRule(placement.queue, t("modeleditor.open_it"), t("modeleditor.at_a_number_waiting"), t("modeleditor.requests_waiting"))}
        {@render copyRule(placement.replicaTTL, t("modeleditor.close_it"), t("modeleditor.after_idle"), t("modeleditor.seconds"))}
        {#if draft[placement.queue] === "auto" || draft[placement.queue] === "0"}
          {@render copyRule(placement.savings, t("modeleditor.minimum_saving"), t("modeleditor.at_least"), t("modeleditor.seconds"))}
        {/if}
        {#if placement.early in form.values}
          <div class="space-y-2 border-t pt-3">
            <div class="flex items-start justify-between gap-4">
              <div class="space-y-1">
                <label for="early-copy-switch" class="text-xs">{t("modeleditor.open_it_early")}</label>
                <p id="early-copy-hint" class="text-xs text-muted-foreground">{t("modeleditor.open_it_early_hint")}</p>
              </div>
              <Switch id="early-copy-switch" class="mt-0.5" {disabled} aria-describedby="early-copy-hint" checked={early} onCheckedChange={toggleEarly} />
            </div>
            {#if early}
              <div class="flex flex-wrap items-center gap-2 text-xs">
                {#each [[placement.early, t("modeleditor.requests_in")], [placement.earlyWindow, t("modeleditor.seconds")]] as [key, unit]}
                  <label class="flex items-center gap-2">
                    <Input class="h-8 w-20 tabular-nums" type="text" inputmode="numeric" aria-label={fieldLabel(key)} aria-invalid={!/^[1-9][0-9]*$/.test(draft[key]) || undefined} bind:value={draft[key]} />
                    <span class="text-muted-foreground">{unit}</span>
                  </label>
                {/each}
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </fieldset>
{/if}

<fieldset {disabled} class="grid min-w-0 grid-cols-1 gap-3 border-t pt-3 sm:grid-cols-2">
  <legend class="pr-3 font-semibold">{t("modeleditor.section_gpu_and_memory")}</legend>
  {#if placement.policyMode in form.values}
    <label class="grid min-w-0 content-start gap-1 text-xs">
      {fieldLabel(placement.policyMode)}
      <select class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm" value={draft[placement.policyMode] || "auto"} onchange={(event) => setPolicy(event.currentTarget.value)}>
        {#each fieldChoices(placement.policyMode, form.choices) ?? [] as option}
          <option value={option}>{displayValue(placement.policyMode, option)}</option>
        {/each}
      </select>
    </label>
  {/if}
  {#if placement.policyGpus in form.values && (draft[placement.policyMode] || "auto") !== "auto"}
    {#if gpus.length}
      <div class="grid min-w-0 content-start gap-1 text-xs" role="group" aria-label={t("modeleditor.field_policy_gpus")}>
        {t("modeleditor.field_policy_gpus")}
        <div class="flex flex-wrap gap-2">
          {#each gpus as uuid, index (uuid)}
            <Button type="button" class="h-9" variant={picked.includes(uuid) ? "default" : "outline"} aria-pressed={picked.includes(uuid)} title={uuid} onclick={() => toggleGpu(uuid)}>GPU {index}</Button>
          {/each}
        </div>
      </div>
    {:else}
      <label class="grid min-w-0 content-start gap-1 text-xs">{fieldLabel(placement.policyGpus)}<Input bind:value={draft[placement.policyGpus]} placeholder="GPU-…" /></label>
    {/if}
  {/if}
  {#if placement.single in form.values}
    <label class="grid min-w-0 content-start gap-1 text-xs">
      {fieldLabel(placement.single)}
      <Input class="tabular-nums" type="text" inputmode="numeric" bind:value={draft[placement.single]} />
      <span class="text-muted-foreground">{t("modeleditor.label_0_disables_single_gpu_placement")}</span>
    </label>
  {/if}
  {#if placement.protected in form.values}
    <label class="grid min-w-0 content-start gap-1 text-xs">
      {fieldLabel(placement.protected)}
      <select class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm" bind:value={draft[placement.protected]}>
        {#each [...new Set([form.values[placement.protected], ...(fieldChoices(placement.protected, form.choices) ?? [])])] as option}
          <option value={option}>{displayValue(placement.protected, option)}</option>
        {/each}
      </select>
      <span class="text-muted-foreground">{t("modeleditor.protected_models_skip_automatic_eviction_and_idle_unload")}</span>
    </label>
  {/if}
  {#if placement.ram in form.values}
    <div class="flex items-start justify-between gap-4 pr-3 sm:col-span-2">
      <div class="space-y-1">
        <label for="ram-contexts-switch" class="text-sm">{fieldLabel(placement.ram)}</label>
        <p class="text-xs text-muted-foreground">{t("modeleditor.contexts_in_ram_hint")}</p>
        {#if form.contextRAMFlags}
          <p class="text-xs">{t("modeleditor.contexts_in_ram_flags")}</p>
        {/if}
      </div>
      <Switch id="ram-contexts-switch" class="mt-0.5" {disabled} checked={draft[placement.ram] === "true"} onCheckedChange={(on) => draft[placement.ram] = String(on)} />
    </div>
  {/if}
  {#if placement.saved in form.values}
    <div class="min-w-0 space-y-2 sm:col-span-2">
      <div class="flex items-start justify-between gap-4 pr-3">
        <div class="space-y-1">
          <label for="saved-contexts-switch" class="text-sm">{fieldLabel(placement.saved)}</label>
          <p class="text-xs text-muted-foreground">{t("modeleditor.saved_contexts_hint")}</p>
        </div>
        <Switch id="saved-contexts-switch" class="mt-0.5" {disabled} checked={saving} onCheckedChange={toggleSaving} />
      </div>
      {#if saving}
        <label class="flex items-center gap-2 text-xs">
          {t("modeleditor.saved_contexts_limit")}
          <Input class="h-8 w-28 tabular-nums" type="text" inputmode="numeric" aria-invalid={!/^[1-9][0-9]*$/.test(draft[placement.saved]) || undefined} bind:value={draft[placement.saved]} />
        </label>
      {/if}
    </div>
  {/if}
  {#if splitGpus.length}
    <div class="grid min-w-0 gap-3 sm:col-span-2 sm:grid-cols-2" role="group" aria-label={t("modeleditor.split_memory_per_gpu")}>
      <p class="text-xs sm:col-span-2">{t("modeleditor.split_memory_per_gpu")}. <span class="text-muted-foreground">{t("modeleditor.label_0_means_this_gpu_does_not_participate_in_the_distributed_instance")}</span></p>
      {#each splitGpus as gpu}
        {@const key = placement.split + gpu}
        <label class="grid min-w-0 content-start gap-1 text-xs" title={gpu}>
          <span>{fieldLabel(key, gpus.map((uuid) => ({ uuid })))} (MiB)</span>
          <Input class="tabular-nums" type="text" inputmode="numeric" bind:value={draft[key]} />
        </label>
      {/each}
    </div>
  {/if}
</fieldset>
