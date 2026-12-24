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
    fieldLabel,
    hasPlacement,
    placement,
    placementGpus,
    replicaFields,
    sections,
    type EditForm,
    type EditReview,
  } from "$lib/modelEditor";
  import { placementStatus } from "../../stores/manualPlacement";
  import LoadWithFields from "./LoadWithFields.svelte";
  import CapabilityFields from "./CapabilityFields.svelte";
  import Message from "./Message.svelte";
  import PlacementFields from "./PlacementFields.svelte";

  let { form, startAtCopies = false }: { form: EditForm; startAtCopies?: boolean } = $props();
  const m = useManager();
  // Same order as the buttons in PlacementFields.
  const cards = $derived($placementStatus?.gpus ?? placementGpus(form.values).map((uuid) => ({ uuid })));
  let draft = $state(untrack(() => ({ ...form.values })));
  const changes = $derived(changedFields(form.values, draft));
  const count = $derived(Object.keys(changes).length);
  let review = $state<EditReview>();
  const replicaInvalid = $derived(draft[placement.replicas] === "2" && replicaFields.some(key => key in draft && draft[key] !== "auto" && !/^(0|[1-9][0-9]*)$/.test(draft[key])));
  const savedInvalid = $derived(placement.saved in draft && !/^(0|[1-9][0-9]*)$/.test(draft[placement.saved]));
  let confirmDivergent = $state(false);
  // The fields stay disabled until the form has loaded, so focus waits for that.
  let focusPending = $state(untrack(() => startAtCopies));
  $effect(() => {
    if (!focusPending || m.loading) return;
    focusPending = false;
    const copies = document.getElementById("second-copy-switch");
    copies?.focus({ preventScroll: true });
    copies?.closest("fieldset")?.scrollIntoView({ block: "center" });
  });
  function close() {
    if (!m.loading && (!count || confirm(t("modeleditor.discard_unsaved_changes")))) {
      m.error = "";
      m.editor = undefined;
    }
  }
</script>

<Dialog.Root open={true} onOpenChange={(open) => { if (!open) close(); }}>
  <Dialog.Content onOpenAutoFocus={(event) => { if (startAtCopies) event.preventDefault(); }} class="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-2xl">
    <Dialog.Header class="pr-6">
      <Dialog.Title>{review ? t("modeleditor.review_changes_alt") : t("modeleditor.edit_model")}</Dialog.Title>
      <Dialog.Description class="font-mono wrap-anywhere">{form.id}</Dialog.Description>
    </Dialog.Header>
    <div class="space-y-4 overflow-y-auto px-1 pb-1">
      {#if review}
        <div class="divide-y rounded-lg border">
          {#each Object.entries(changes) as [key, value]}
            <div class="grid grid-cols-2 gap-2 p-3 wrap-anywhere">
              <strong class="col-span-2 wrap-anywhere">{fieldLabel(key, cards)}</strong>
              <del class="text-muted-foreground">{displayValue(key, form.values[key], cards)}</del>
              <ins class="font-medium no-underline">{displayValue(key, value, cards)}</ins>
            </div>
          {/each}
        </div>
        {#if review.memory}
          {@const mem = review.memory}
          <div class="rounded-md bg-muted p-3">
            <strong>{t("modeleditor.estimated_memory")} {mem.fit === "no" ? t("modeleditor.exceeds_limits") : mem.fit === "ok" ? t("estimatecard.fits") : mem.fit === "tight" ? t("estimatecard.tight") : mem.fit}</strong>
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
            <p>{t("modeleditor.these_gpu_copies_have_different_saved_values")} {form.divergent.map((key) => fieldLabel(key, cards)).join(", ")}.</p>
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
        {#if "loadWith" in form.values}
          <LoadWithFields id={form.id} bind:draft disabled={m.loading} />
        {/if}
        {#if "capabilities.tools" in form.values}
          <CapabilityFields id={form.id} bind:draft disabled={m.loading} />
        {/if}
        {#if hasPlacement(form.values)}
          <PlacementFields {form} bind:draft disabled={m.loading} />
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
          <Button disabled={m.loading || !count || replicaInvalid || savedInvalid || !!form.divergent?.length && !confirmDivergent} onclick={() => m.reviewEdit(changes, confirmDivergent, (r) => review = r)}>{t("modeleditor.review_changes")}{count})</Button>
        {/if}
      </div>
    </div>
  </Dialog.Content>
</Dialog.Root>
