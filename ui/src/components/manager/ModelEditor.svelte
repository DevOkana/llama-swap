<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { useManager } from "$lib/managerStore.svelte";
  import {
    changedFields,
    displayValue,
    fieldChoices,
    fieldLabel,
    hasPlacement,
    placement,
    placementGpus,
    replicaFields,
    replicaEffective,
    sections,
    type EditForm,
    type EditReview,
  } from "$lib/modelEditor";
  import Message from "./Message.svelte";

  let { form }: { form: EditForm } = $props();
  const m = useManager();
  let draft = $state(untrack(() => ({ ...form.values })));
  const changes = $derived(changedFields(form.values, draft));
  const count = $derived(Object.keys(changes).length);
  let review = $state<EditReview>();
  const replicaInvalid = $derived(draft[placement.replicas] === "2" && replicaFields.some(key => key in draft && draft[key] !== "auto" && !/^(0|[1-9][0-9]*)$/.test(draft[key])));
  let confirmDivergent = $state(false);
  function close() {
    if (!m.loading && (!count || confirm(t("modeleditor.discard_unsaved_changes")))) {
      m.error = "";
      m.editor = undefined;
    }
  }
</script>

<Dialog.Root open={true} onOpenChange={(open) => { if (!open) close(); }}>
  <Dialog.Content class="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-2xl">
    <Dialog.Header class="pr-6">
      <Dialog.Title>{review ? t("modeleditor.review_changes_alt") : t("modeleditor.edit_model")}</Dialog.Title>
      <Dialog.Description class="font-mono wrap-anywhere">{form.id}</Dialog.Description>
    </Dialog.Header>
    <div class="space-y-4 overflow-y-auto px-1 pb-1">
      {#if review}
        <div class="divide-y rounded-lg border">
          {#each Object.entries(changes) as [key, value]}
            <div class="grid grid-cols-2 gap-2 p-3 wrap-anywhere">
              <strong class="col-span-2 wrap-anywhere">{fieldLabel(key)}</strong>
              <del class="text-muted-foreground">{displayValue(key, form.values[key])}</del>
              <ins class="font-medium no-underline">{displayValue(key, value)}</ins>
            </div>
          {/each}
        </div>
        {#if review.memory}
          {@const mem = review.memory}
          <div class="rounded-md bg-muted p-3">
            <strong>{t("modeleditor.estimated_memory")} {mem.fit === "no" ? t("modeleditor.exceeds_limits") : mem.fit}</strong>
            <p>{mem.vram.toLocaleString(intlLocale() ?? "en-US")} MiB VRAM · {mem.ram.toLocaleString(intlLocale() ?? "en-US")} MiB RAM</p>
            {#if mem.train && mem.ctx > mem.train}<p>{t("modeleditor.context_exceeds_the_training_length_of")} {mem.train} tokens.</p>{/if}
          </div>
        {:else if review.memory === null}
          <p>{t("modeleditor.memory_estimate_unavailable_check_hardware_limits_before_loading")}</p>
        {/if}
        {#if review.memory !== undefined}<p>{t("modeleditor.review_any_manual_capacity_reservations_in_settings_after_saving")}</p>{/if}
        {#if placement.replicas in changes || replicaFields.some(key => key in changes)}
          <p role="alert" class="rounded-md border border-amber-500 p-3">{t("modeleditor.this_change_is_applied_once_no_model_is_loaded_unload_the_running_mode")}</p>
        {/if}
        <p class="text-muted-foreground">{t("modeleditor.the_task_waits_until_no_models_are_loaded_and_no_requests_are_active_t")}</p>
      {:else}
        {#if form.divergent?.length}
          <div class="rounded-md border border-amber-500 p-3 text-sm" role="alert">
            <p>{t("modeleditor.these_gpu_copies_have_different_saved_values")} {form.divergent.map(fieldLabel).join(", ")}.</p>
            <label class="mt-2 flex items-start gap-2"><input type="checkbox" bind:checked={confirmDivergent} />{t("modeleditor.apply_the_reviewed_shared_changes_to_every_copy_including_those_differ")}</label>
          </div>
        {/if}
        {#each sections as [title, keys]}
          <fieldset disabled={m.loading} class="grid min-w-0 grid-cols-1 gap-3 border-t pt-3 sm:grid-cols-2">
            <legend class="pr-3 font-semibold">{t(title)}</legend>
            {#each keys as key}
              {#if key in form.values}
                {#if key === "context"}
                  <div class="flex items-end gap-2">
                    <label class="grid min-w-0 flex-1 gap-1 text-xs">{fieldLabel(key)}<Input bind:value={draft[key]} placeholder={t("modeleditor.default")} /></label>
                    <Button type="button" variant="outline" disabled={m.loading} onclick={() => m.calculateEditContext(changes, (context, singleMiB) => { draft[key] = String(context); if (singleMiB !== undefined && placement.single in draft) draft[placement.single] = String(singleMiB); })}>{t("modeleditor.calculate")}</Button>
                  </div>
                {:else}
                <label class={["grid min-w-0 gap-1 text-xs", key === "projector" && "sm:col-span-2"]}>
                  {fieldLabel(key)}
                  {#if form.choices[key]}
                    <select class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm" bind:value={draft[key]}>
                      {#if !form.choices[key].includes(form.values[key])}
                        <option value={form.values[key]}>{displayValue(key, form.values[key])}</option>
                      {/if}
                      {#each form.choices[key] as option}
                        <option value={option}>{displayValue(key, option)}</option>
                      {/each}
                    </select>
                  {:else}
                    <Input bind:value={draft[key]} placeholder={t("modeleditor.default")} />
                  {/if}
                  {#if key === "aliases"}<span class="text-muted-foreground">{t("modeleditor.aliases_route_to_the_same_process_so_clients_can_keep_their_existing_m")}</span>{/if}
                  {#if key === "reasoningOffAliases"}<span class="text-muted-foreground">{t("modeleditor.each_name_must_also_appear_in_aliases_it_sets_chat_template_kwargs_ena")}</span>{/if}
                </label>
                {/if}
              {/if}
            {/each}
            {#if title === "modeleditor.section_routing_and_limits"}
              <p class="text-xs text-muted-foreground sm:col-span-2">{t("modeleditor.idle_timeout_uses_1_for_the_global_setting_and_0_to_keep_the_model_loa")}</p>
            {:else if title === "modeleditor.section_startup_flags"}
              <p class="text-xs text-muted-foreground sm:col-span-2">{t("modeleditor.only_unambiguous_llama_server_flags_are_editable_shared_macros_and_oth")}</p>
            {/if}
          </fieldset>
        {/each}
        {#if hasPlacement(form.values)}
          <fieldset disabled={m.loading} class="placement grid min-w-0 gap-3" aria-describedby="placement-help">
            <legend class="placement-legend">{t("modeleditor.gpu_placement")}</legend>
            <p id="placement-help" class="placement-help">
              {t("modeleditor.a_single_copy_runs_on_one_gpu_with_two_copies_enabled_another_request_")}
            </p>
            {#if placement.policyMode in form.values}
              <label class="placement-row grid min-w-0 gap-1">
                <span>{fieldLabel(placement.policyMode)}</span>
                <select class="placement-select" bind:value={draft[placement.policyMode]}>
                  {#each fieldChoices(placement.policyMode, form.choices) ?? [] as option}
                    <option value={option}>{displayValue(placement.policyMode, option)}</option>
                  {/each}
                </select>
                <span class="placement-hint">{t("modeleditor.saved_with_model_settings_the_runtime_selector_applies_changes_without")}</span>
              </label>
            {/if}
            {#if placement.policyGpus in form.values}
              <label class="placement-row grid min-w-0 gap-1">
                <span>{fieldLabel(placement.policyGpus)}</span>
                <Input class="placement-input" bind:value={draft[placement.policyGpus]} placeholder="GPU-…" />
                <span class="placement-hint">{t("modeleditor.use_the_complete_configured_split_gpu_set_for_split_mode")}</span>
              </label>
            {/if}
            {#if placement.single in form.values}
              <label class="placement-row grid min-w-0 gap-1">
                <span>{fieldLabel(placement.single)}</span>
                <span class="flex min-w-0 items-center gap-2">
                  <Input class="placement-input" type="text" inputmode="numeric" pattern="[0-9]*" bind:value={draft[placement.single]} />
                  <span class="placement-unit">MiB</span>
                </span>
                <span class="placement-hint">{t("modeleditor.label_0_disables_single_gpu_placement")}</span>
              </label>
            {/if}
            <div class="grid min-w-0 gap-3 sm:grid-cols-2">
              {#if placement.replicas in form.values}
                <label class="placement-row grid min-w-0 gap-1">
                  <span>{fieldLabel(placement.replicas)}</span>
                  <select class="placement-select" bind:value={draft[placement.replicas]}>
                    {#if !(fieldChoices(placement.replicas, form.choices) ?? []).includes(form.values[placement.replicas])}
                      <option value={form.values[placement.replicas]}>{displayValue(placement.replicas, form.values[placement.replicas])}</option>
                    {/if}
                    {#each fieldChoices(placement.replicas, form.choices) ?? [] as option}
                      <option value={option}>{displayValue(placement.replicas, option)}</option>
                    {/each}
                  </select>
                  <span class="placement-hint">{t("modeleditor.a_second_copy_waits_for_an_idle_gpu")}</span>
                </label>
              {/if}
              {#if placement.protected in form.values}
                <label class="placement-row grid min-w-0 gap-1">
                  <span>{fieldLabel(placement.protected)}</span>
                  <select class="placement-select" bind:value={draft[placement.protected]}>
                    {#if !(fieldChoices(placement.protected, form.choices) ?? []).includes(form.values[placement.protected])}
                      <option value={form.values[placement.protected]}>{displayValue(placement.protected, form.values[placement.protected])}</option>
                    {/if}
                    {#each fieldChoices(placement.protected, form.choices) ?? [] as option}
                      <option value={option}>{displayValue(placement.protected, option)}</option>
                    {/each}
                  </select>
                  <span class="placement-hint">{t("modeleditor.protected_models_skip_automatic_eviction_and_idle_unload")}</span>
                </label>
              {/if}
            </div>
            {#if draft[placement.replicas] === "2"}
              <p class="placement-hint">{t("modeleditor.the_second_copy_starts_only_on_an_empty_gpu_and_never_unloads_other_mo")}</p>
              {#each [placement.queue, placement.replicaTTL] as key}
                {@render replicaField(key)}
              {/each}
              <details>
                <summary>{t("modeleditor.advanced")}</summary>
                {@render replicaField(placement.savings)}
              </details>
            {/if}
            {#if placementGpus(form.values).length}
              <div class="grid min-w-0 gap-2">
                <span class="placement-heading">{t("modeleditor.split_memory_per_gpu")}</span>
                {#each placementGpus(form.values) as gpu}
                  {@const key = placement.split + gpu}
                  <label class="placement-row placement-gpu grid min-w-0 gap-1">
                    <span class="placement-uuid">{fieldLabel(key)}</span>
                    <span class="flex min-w-0 items-center gap-2">
                      <Input class="placement-input" type="text" inputmode="numeric" pattern="[0-9]*" bind:value={draft[key]} />
                      <span class="placement-unit">MiB</span>
                    </span>
                  </label>
                {/each}
                <span class="placement-hint">{t("modeleditor.label_0_means_this_gpu_does_not_participate_in_the_distributed_instance")}</span>
              </div>
            {/if}
          </fieldset>
        {/if}
      {/if}
    </div>
    <div class="space-y-2 border-t pt-3">
      <Message />
      <div class="flex flex-wrap justify-end gap-2">
        {#if review}
          <Button variant="outline" disabled={m.loading} onclick={() => { review = undefined; m.error = ""; }}>{t("modeleditor.back")}</Button>
          <Button disabled={m.loading} onclick={() => m.applyEdit(changes, review!.preview, confirmDivergent)}>{t("modeleditor.save_when_idle")}</Button>
        {:else}
          <Button variant="ghost" disabled={m.loading || !count} onclick={() => { draft = { ...form.values }; m.error = ""; }}>{t("modeleditor.reset")}</Button>
          <Button variant="outline" disabled={m.loading} onclick={close}>{t("modeleditor.cancel")}</Button>
          <Button disabled={m.loading || !count || replicaInvalid || !!form.divergent?.length && !confirmDivergent} onclick={() => m.reviewEdit(changes, confirmDivergent, (r) => review = r)}>{t("modeleditor.review_changes")}{count})</Button>
        {/if}
      </div>
    </div>
  </Dialog.Content>
</Dialog.Root>

{#snippet replicaField(key: string)}
  {#if key in form.values}
    <label class="placement-row grid gap-1">
      <span>{fieldLabel(key)}</span>
      <select aria-label={fieldLabel(key) + " mode"} value={draft[key] === "auto" ? "auto" : "manual"} onchange={(e) => draft[key] = e.currentTarget.value === "auto" ? "auto" : ""}>
        <option value="auto">{t("modeleditor.automatic")}</option>
        <option value="manual">{t("modeleditor.manual")}</option>
      </select>
      {#if draft[key] === "auto"}
        <span class="placement-hint">{key === placement.savings ? t("modeleditor.any_positive_measured_saving_load_time_included") : form.values[key] === "auto" ? replicaEffective(form.replicaSettings?.[key]) : t("modeleditor.pending_measurement") }{#if key === placement.replicaTTL && form.replicaSettings?.[key]?.source !== "measured"} {t("modeleditor.inherits_model_idle_timeout_until_measured")}{/if}</span>
        {#if key === placement.queue}<span class="placement-hint">{t("modeleditor.uses_measured_eta_savings_when_available_detected_primary_slots_are_us")}</span>{/if}
      {:else}
        <Input aria-label={fieldLabel(key)} class="placement-input" type="text" inputmode="numeric" bind:value={draft[key]} />
        <span class="placement-hint">{t("modeleditor.manual")}{key === placement.queue ? t("modeleditor.zero_uses_estimated_savings") : key === placement.replicaTTL ? t("modeleditor.zero_inherits_model_idle_timeout") : ""}</span>
      {/if}
    </label>
  {/if}
{/snippet}

<style>
  .placement {
    --placement-ink: #f4f4ec;
    --placement-muted: #a6a69c;
    --placement-line: #33342e;
    --placement-accent: #00e676;
    background: #0b0c0a;
    color: var(--placement-ink);
    color-scheme: dark;
    border: 1px solid var(--placement-line);
    border-radius: 0;
    padding: 0.75rem;
    font-family: "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-variant-numeric: tabular-nums;
    font-size: 0.75rem;
    line-height: 1.5;
  }

  .placement-legend {
    padding: 0 0.5rem;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }

  .placement-help {
    color: var(--placement-muted);
    max-width: 68ch;
  }

  .placement-heading {
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }

  .placement-row {
    border-top: 1px solid var(--placement-line);
    padding-top: 0.5rem;
  }

  .placement-gpu {
    gap: 0.25rem;
  }

  .placement-uuid {
    overflow-wrap: anywhere;
    word-break: break-all;
    color: var(--placement-ink);
  }

  .placement-hint {
    color: var(--placement-muted);
    font-size: 0.6875rem;
  }

  .placement-unit {
    color: var(--placement-muted);
    flex: none;
    font-size: 0.6875rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .placement select {
    width: 100%;
    min-width: 0;
    height: 2.25rem;
    padding: 0 0.5rem;
    color: var(--placement-ink);
    background: #0b0c0a;
    border: 1px solid var(--placement-line);
    border-radius: 0;
    font: inherit;
  }

  .placement :global(.placement-input) {
    width: 100%;
    min-width: 0;
    height: 2.25rem;
    color: var(--placement-ink);
    background: #0b0c0a;
    border: 1px solid var(--placement-line);
    border-radius: 0;
    font: inherit;
    font-variant-numeric: tabular-nums;
    box-shadow: none;
  }

  .placement select:focus-visible,
  .placement :global(.placement-input):focus-visible {
    outline: 1px solid var(--placement-accent);
    outline-offset: 1px;
    border-color: var(--placement-accent);
    box-shadow: none;
  }

  .placement :global(.placement-input)::placeholder {
    color: var(--placement-muted);
  }
</style>
