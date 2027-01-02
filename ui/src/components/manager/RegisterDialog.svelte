<script lang="ts">
  import { gpuName } from "$lib/gpuNames";
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { useManager } from "$lib/managerStore.svelte";
  import { untrack } from "svelte";
  import SourceTags from "../SourceTags.svelte";
  import CapabilityChecks from "./CapabilityChecks.svelte";
  import EstimateCard from "./EstimateCard.svelte";
  import EstimateSettings from "./EstimateSettings.svelte";
  const m = useManager();
  let busy = $derived(!!m.running.length);
  $effect(() => {
    if (m.action === "register" && m.contextAutomatic && m.registration && m.tpl) {
      m.template; m.kv; m.projector; m.policy; m.reserve; m.gpu; m.split;
      void m.calculateContext();
    }
  });
  $effect(() => {
    if (m.action !== "register" || !m.registration) return;
    m.projector;
    untrack(() => void m.loadProfile());
  });
</script>

<Dialog.Header>
  <Dialog.Title>{m.plan ? t("registerdialog.review_registration") : t("registerdialog.register_model")}</Dialog.Title>
  <Dialog.Description class="wrap-anywhere">{m.selected?.path}</Dialog.Description>
</Dialog.Header>
{#if m.plan}
  {#if m.plan.estimate}<EstimateCard estimate={m.plan.estimate} split={m.plan.split} />{/if}
  {#if m.plan.split}
    <section class="space-y-2 rounded-md border p-3" aria-label={t("registerdialog.divided_between_two_gpus")}>
      <h3 class="font-medium">{t("registerdialog.divided_between_two_gpus")}</h3>
      {#each m.plan.split.gpus as gpu (gpu.uuid)}
        <p class="text-sm" title={gpu.uuid}>{t("registerdialog.split_row", { gpu: gpuName(gpu.uuid, m.status?.gpus), layers: gpu.layers, reserve: (gpu.reserveMiB / 1024).toFixed(1), usable: (gpu.usableMiB / 1024).toFixed(1) })}</p>
      {/each}
      <p class="text-xs text-muted-foreground">{t("registerdialog.split_cost")}</p>
    </section>
  {/if}
  {#if m.plan.gpuModels?.length}
    <section class="space-y-2 rounded-md border p-3" aria-label={t("registerdialog.gpu_assignment_preview")}>
      <h3 class="font-medium">{t("registerdialog.gpu_assignment_preview")}</h3>
      {#each m.plan.gpuModels as copy (copy.id)}
        <p class="text-sm" title={copy.uuid}>{copy.id} · {gpuName(copy.uuid, m.status?.gpus)} · {copy.pool || t("registerdialog.fixed_gpu")} · {copy.capacityMiB ? (copy.capacityMiB / 1024).toFixed(1) + " GiB" : ""}</p>
        {#if !copy.fits}<p class="text-sm text-destructive">{t("registerdialog.this_copy_is_estimated_to_exceed_this_gpu_s_vram")}</p>{/if}
      {/each}
    </section>
  {/if}
  <p>{t("registerdialog.context")} {m.ctx.toLocaleString(intlLocale())} {t("registerdialog.tokens_kv_cache")} {m.kv}</p>
  <pre class="min-w-0 overflow-auto rounded-md border bg-muted p-3 text-xs">{m.plan.diff}</pre>
  <p>{t("registerdialog.llama_swap_will_back_up_and_reload_the_configuration_the_model_loads_o")}</p>
  {#if busy}<p>{t("registerdialog.wait_for_the_server_to_be_idle_then_close_this_dialog_and_refresh")}</p>{/if}
  <Dialog.Footer>
    <Button
      variant="outline"
      disabled={m.loading}
      onclick={() => {
        m.plan = undefined;
        m.error = "";
      }}
    >
      {t("registerdialog.edit")}
    </Button>
    <Button disabled={m.loading || busy} onclick={() => m.apply()}>{t("registerdialog.apply_registration")}</Button>
  </Dialog.Footer>
{:else}
  <form
    class="grid min-w-0 gap-4"
    onsubmit={(e) => {
      e.preventDefault();
      m.preview();
    }}
  >
    <fieldset disabled={m.loading} class="grid min-w-0 gap-4">
    <label class="grid gap-1.5">{t("registerdialog.model_name")}<Input required minlength={2} maxlength={64} bind:value={m.name} /></label>
    <label class="grid gap-1.5">{t("registerdialog.additional_names_comma_separated")}<Input bind:value={m.aliases} placeholder={t("registerdialog.model_no_thinking")} /></label>
    <p class="-mt-3 text-xs text-muted-foreground">{t("registerdialog.all_names_use_one_server_process_clients_can_keep_requesting_their_exi")}</p>
    {#if m.aliases.trim()}
      <label class="grid gap-1.5">{t("registerdialog.names_with_reasoning_off")}<Input bind:value={m.reasoningOffAliases} placeholder={t("registerdialog.model_no_thinking")} /></label>
      <p class="-mt-3 text-xs text-muted-foreground">{t("registerdialog.these_names_set_chat_template_kwargs_enable_thinking_to_false_for_that")}</p>
    {/if}

    {#if m.status?.placementActive}
      <div class="grid gap-1.5">
        <strong>GPU</strong>
        <span>{t("registerdialog.automatic_fulcro_one_shared_registration_across_the_configured_gpus")}</span>
        {#if (m.status.gpus?.length ?? 0) > 1}
          <label class="flex items-center gap-2"><input type="checkbox" bind:checked={m.split} />{t("registerdialog.divide_between_two_gpus")}</label>
          <p class="text-xs text-muted-foreground">{t("registerdialog.divide_help")}</p>
        {/if}
      </div>
    {:else if m.status?.gpus?.length}
      <label class="grid gap-1.5">GPU
        <select class="h-9 rounded-md border border-input bg-background px-3" bind:value={m.gpu}>
          <option value="">{t("registerdialog.default_single_model")}</option>
          {#each m.status.gpus as gpu (gpu.uuid)}<option value={gpu.uuid}>GPU {gpu.index} · {gpu.name} · {(gpu.vramMiB / 1024).toFixed(1)} GiB</option>{/each}
        </select>
      </label>
      {#each m.status.gpus.filter((gpu) => m.gpu === gpu.uuid) as gpu (gpu.uuid)}
        {#if Object.keys(m.status.capacityPools ?? {}).length > 1 && !m.status.gpuPoolAssignments?.[gpu.uuid]}
          <label class="grid gap-1.5">{t("registerdialog.capacity_pool_for_gpu")} {gpu.index}
            <select class="h-9 rounded-md border border-input bg-background px-3" value={m.gpuPools[gpu.uuid] ?? m.status.gpuPoolAssignments?.[gpu.uuid] ?? ""} onchange={(event) => m.gpuPools[gpu.uuid] = event.currentTarget.value}>
              <option value="">{t("registerdialog.choose_a_pool")}</option>
              {#each Object.keys(m.status.capacityPools ?? {}) as pool}<option value={pool}>{pool}</option>{/each}
            </select>
          </label>
          <label class="grid gap-1.5">{t("registerdialog.capacity_pool_unit_if_the_total_is_ambiguous")}
            <select class="h-9 rounded-md border border-input bg-background px-3" value={m.gpuPoolUnits[gpu.uuid] ?? ""} onchange={(event) => m.gpuPoolUnits[gpu.uuid] = event.currentTarget.value}>
              <option value="">{t("registerdialog.infer_from_gpu_memory")}</option>
              <option value="MiB">MiB</option>
              <option value="GiB">GiB</option>
            </select>
          </label>
        {/if}
      {/each}
    {/if}

    <section class="grid gap-2 rounded-md border p-3" aria-label={t("registerdialog.automatic_context")}>
      <div class="flex items-center justify-between gap-2">
        <label for="registration-context" class="font-medium">{t("registerdialog.context_2")}</label>
        <Button type="button" size="sm" variant="outline" onclick={() => {
          if (m.contextAutomatic) {
            m.contextAutomatic = false;
            if (m.ctx < 512) m.ctx = m.tpl?.defaultCtx ?? 8192;
          } else {
            m.contextAutomatic = true;
            m.ctx = 0;
            void m.calculateContext();
          }
        }}>
          {m.contextAutomatic ? t("registerdialog.set_manually") : t("registerdialog.calculate_automatically")}
        </Button>
      </div>
      {#if m.contextAutomatic}
        <p aria-live="polite">{t("registerdialog.automatic")} {m.autoContextPending ? t("registerdialog.calculating") : m.ctx ? m.ctx.toLocaleString(intlLocale()) : t("registerdialog.calculating")} tokens
          {#if m.contextPerSlot > 0 && m.contextPerSlot !== m.ctx} · {m.contextPerSlot.toLocaleString(intlLocale())} {t("registerdialog.per_request")} {m.contextSequences}{/if}
        </p>
        {#if m.contextEstimate}
          <p>{m.contextSplit ? t("registerdialog.divided_between_two_gpus") : m.contextEstimate.fit === "no" ? t("registerdialog.does_not_fit_on_one_gpu") : m.contextEstimate.fit === "tight" ? t("registerdialog.fits_with_little_headroom") : t("registerdialog.fits_on_one_gpu")} · {m.contextEstimate.vramGiB.toFixed(1)} GiB VRAM</p>
        {/if}
        {#if m.contextError}<p role="alert" class="text-destructive">{m.contextError}</p>{/if}
      {:else}
        <Input id="registration-context" type="number" min="512" max={m.tpl?.maxCtx} bind:value={m.ctx} />
      {/if}
    </section>
    <fieldset class="grid min-w-0 gap-3 rounded-md border p-3">
      <legend class="px-1 font-medium">{t("capabilityfields.what_the_model_can_do")}</legend>
      <CapabilityChecks
        checked={(name) => m.abilities.includes(name)}
        toggle={(name, on) => m.toggleAbility(name, on)}
        disabled={(name) => !m.projector && (name === "vision" || name === "audio")}
      />
      <p class="text-xs text-muted-foreground">{m.projector ? "" : t("registerdialog.image_and_audio_need_a_projector")} {t("registerdialog.filled_in_from_the_file_and_repository")}</p>
      {#if m.profile?.source.tags?.length}<SourceTags tags={m.profile.source.tags} />{/if}
      {#if m.profileError}<p class="text-xs text-muted-foreground">{t("capabilityfields.repository_not_read")} {m.profileError}</p>{/if}
    </fieldset>
    <details class="rounded-md border p-3">
      <summary class="cursor-pointer font-medium">{t("registerdialog.advanced_settings")}</summary>
      <div class="mt-3 grid gap-4">
        <EstimateSettings local />
        {#if m.modelInfo?.repo}<p class="text-xs">{t("registerdialog.model_source")} {m.modelInfo.repo}</p>{/if}
        {#if m.modelInfo?.reasoning}
          <label class="grid gap-1.5">
            {t("registerdialog.reasoning")}
            <select class="h-9 rounded-md border border-input bg-background px-3" bind:value={m.reasoning}>
              <option value="">{t("registerdialog.use_template_default")}</option><option value="on">{t("registerdialog.on")}</option><option value="off">{t("registerdialog.off")}</option>
            </select>
            <span>{t("registerdialog.template_default")} {m.modelInfo.reasoningDefault}{t("registerdialog.choose_on_or_off_to_override_it")}</span>
          </label>
        {/if}
      </div>
    </details>
    </fieldset>
    <Button type="submit" disabled={m.loading || m.invalid}>{t("registerdialog.validate_and_preview")}</Button>
  </form>
{/if}
