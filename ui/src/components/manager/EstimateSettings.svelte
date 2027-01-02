<script lang="ts">
  import HelpTip from "./HelpTip.svelte";
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { useManager } from "$lib/managerStore.svelte";
  import { bytes } from "$lib/manager";
  import { estimateFieldErrors, reserveDescription } from "$lib/estimateSettings";
  const m = useManager();
  const id = $props.id();
  let { local = false }: { local?: boolean } = $props();
  let projector = $derived(local ? m.projector : m.mmproj);
  let fieldErrors = $derived(m.tpl ? estimateFieldErrors(m.tpl, m.ctx, m.kv, m.policy, m.reserve) : []);
</script>

<div class={["grid gap-3 sm:grid-cols-2", !local && "xl:grid-cols-3"]}>
  <div class="field">
    <span class="flex items-center gap-1"><label for={id + "-template"}>{t("estimatesettings.template")}</label><HelpTip text={t("estimatesettings.sets_how_llama_server_starts_flags_such_as_ngl_ot_and_load_mode_decide")} /></span>
    <select id={id + "-template"} value={m.template} onchange={(e) => m.defaults(e.currentTarget.value)}>
      {#each m.templates as template}<option value={template.name}>{template.name}{m.status?.routerUse === "capacity" ? "" : " · " + template.group}</option>{/each}
    </select>
  </div>
  <label>
    {t("estimatesettings.context")}
    <input type="number" min="512" max={m.tpl?.maxCtx} required bind:value={m.ctx} />
    <span>{t("estimatesettings.history_prompt_and_reply_share_this_budget")}
      {#if m.tpl}{t("estimatesettings.template_default")} {m.tpl.defaultCtx.toLocaleString(intlLocale())} {t("estimatesettings.range_512")}{m.tpl.maxCtx.toLocaleString(intlLocale())}.{/if}</span>
  </label>
  <div class="field">
    <span class="flex items-center gap-1"><label for={id + "-kv_cache"}>{t("estimatesettings.kv_cache")}</label><HelpTip text={t("estimatesettings.cache_precision_q8_0_uses_about_half_the_memory_of_f16")} /></span>
    <select id={id + "-kv_cache"} bind:value={m.kv}>
      {#each m.tpl?.kvTypes ?? [] as k}<option>{k}</option>{/each}
    </select>
  </div>
  {#if local ? m.localProjectors.length > 0 : !!m.repo?.quants?.some((q) => q.mmproj)}
  <div class="field">
    <span class="flex items-center gap-1"><label for={id + "-vision_projector"}>{t("estimatesettings.vision_projector")}</label><HelpTip text={t("estimatesettings.optional_mmproj_file_for_image_input")} /></span>
    <select id={id + "-vision_projector"}
      value={projector}
      onchange={(e) => {
        if (local) m.projector = e.currentTarget.value;
        else m.mmproj = e.currentTarget.value;
      }}
    >
      <option value="">{t("estimatesettings.none")}</option>
      {#if local}
        {#each m.localProjectors as file}<option value={file}>{file}</option>{/each}
      {:else}
        {#each m.repo?.quants?.filter((q) => q.mmproj) ?? [] as q}<option value={q.name}>
            {q.name} · {bytes(q.size)}
          </option>{/each}
      {/if}
    </select>
  </div>
  {/if}
  <div class="field">
    <span class="flex items-center gap-1"><label for={id + "-input_tensor_placement"}>{t("estimatesettings.input_tensor_placement")}</label><HelpTip text={t("estimatesettings.move_compatible_input_tables_when_they_fit_existing_overrides_and_on_d")} /></span>
    <select id={id + "-input_tensor_placement"} bind:value={m.policy}>
      <option value="gpu">{t("estimatesettings.gpu_first")}</option>
      <option value="balanced">{t("estimatesettings.balanced")}</option>
      <option value="manual">{t("estimatesettings.manual_template_only")}</option>
    </select>
  </div>
  {#if m.policy !== "manual"}
    <label>
      {t("estimatesettings.vram_reserve")}
      <input type="number" min="0" max="100" step="1" required bind:value={m.reserve} />
      <span>{reserveDescription(m.policy, m.reserve)}</span>
    </label>
  {/if}
</div>
{#if !m.tpl}<p role="alert">{t("estimatesettings.configure_a_template_to_enable_estimates_and_registration")}</p>
{:else}
  {#each fieldErrors as error}<p role="alert">{error}</p>{/each}
{/if}

<style>
  label:not([for]), .field {
    display: grid;
    align-content: start;
    min-width: 0;
    gap: 0.375rem;
    font-weight: 500;
  }
  span:not(.flex) {
    color: var(--muted-foreground);
    font-size: 0.75rem;
    font-weight: 400;
  }
  input,
  select {
    min-width: 0;
    height: 2.25rem;
    border: 1px solid var(--input);
    background: var(--background);
    border-radius: 0.375rem;
    padding-inline: 0.75rem;
  }
</style>
