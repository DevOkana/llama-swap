<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import HelpTip from "./HelpTip.svelte";
  import { Input } from "$lib/components/ui/input";
  import { Textarea } from "$lib/components/ui/textarea";
  import { ChevronRight } from "@lucide/svelte";
  import { clampDefaultContext, kvTypes, type Draft } from "$lib/managerSettings";
  let { templates = $bindable(), groups, capacity = false }: { templates: Draft["templates"]; groups: string[]; capacity?: boolean } = $props();
  let sortedTemplates = $derived([...templates].sort((a, b) => a.name.localeCompare(b.name)));
</script>

<ListCard label={t("settingstemplates.templates")} count={templates.length} height="45dvh">
  {#snippet controls()}<HelpTip text={t("settingstemplates.purpose")} />{/snippet}
  {#each sortedTemplates as template (template.name)}
    <details class="group min-w-0">
      <summary class="flex min-w-0 cursor-pointer flex-wrap items-center gap-2 px-3 py-2 text-sm">
        <ChevronRight class="size-4 shrink-0 group-open:rotate-90" />
        <strong class="min-w-0 font-medium wrap-anywhere">{template.name || t("settingstemplates.new_template")}</strong>
        <span class="min-w-0 text-xs text-muted-foreground wrap-anywhere sm:ml-auto">{t("settingstemplates.automatic_context")}{!capacity ? ` · ${template.group}` : ""}</span>
      </summary>
      <div class="grid min-w-0 gap-4 border-t p-3">
        <fieldset class="grid min-w-0 gap-3">
          <legend class="mb-2 text-sm font-medium">{t("settingstemplates.identity_group")} <HelpTip text={t("settingstemplates.name_help") + " " + t("settingstemplates.command_help")} /></legend>
          <label>{t("settingstemplates.template_name")}<Input readonly maxlength={32} bind:value={template.name} /></label>
          <label>
            {t("settingstemplates.command_cmd")}<Textarea class="min-w-0 font-mono text-xs md:text-xs" rows={3} readonly required spellcheck={false} bind:value={template.cmd} />
          </label>
        </fieldset>
        <fieldset class="grid min-w-0 gap-3 border-t pt-3 sm:grid-cols-2">
          <legend class="text-sm font-medium">{t("settingstemplates.model_defaults_group")}</legend>
          {#if !capacity}<label>
            {t("settingstemplates.group")}<select class="h-8 w-full min-w-0 rounded-lg border border-input bg-background px-2 text-sm" required bind:value={template.group}>
              {#each groups as group}<option value={group}>{group}</option>{/each}
            </select><span class="text-muted-foreground">{t("settingstemplates.group_help")}</span>
          </label>{/if}
          <label>{t("settingstemplates.ttl_seconds")}<Input type="number" required min="0" bind:value={template.ttl} /><span class="text-muted-foreground">{t("settingstemplates.ttl_help")}</span></label>
        </fieldset>
        <fieldset class="grid min-w-0 gap-3 border-t pt-3">
          <legend class="text-sm font-medium">{t("settingstemplates.context_group")}</legend>
          <div class="grid min-w-0 gap-3 sm:grid-cols-2">
            <div class="grid content-start gap-1 text-xs">{t("settingstemplates.automatic_context")}<span class="text-muted-foreground">{t("settingstemplates.chosen_from_the_model_and_available_gpu_memory")}</span></div>
            <label>{t("settingstemplates.max_context")}<Input type="number" required min="512" bind:value={template.maxCtx} oninput={() => clampDefaultContext(template)} /><span class="text-muted-foreground">{t("settingstemplates.max_help")}</span></label>
          </div>
          <fieldset class="min-w-0">
            <legend class="mb-2 text-xs">{t("settingstemplates.kv_types")}</legend>
            <p class="mb-2 text-xs text-muted-foreground">{t("settingstemplates.kv_help")}</p>
            <div class="flex flex-wrap gap-3">
              {#each kvTypes as kv}
                <label class="flex items-center gap-1.5 font-mono text-xs">
                  <input type="checkbox" class="accent-primary" checked={template.kvTypes.includes(kv)} onchange={(e) => (template.kvTypes = e.currentTarget.checked ? [...template.kvTypes, kv] : template.kvTypes.filter((v) => v !== kv))} />{kv}
                </label>
              {/each}
            </div>
          </fieldset>
        </fieldset>
      </div>
    </details>
  {/each}
</ListCard>

<style>
  label:not(.flex) {
    display: grid;
    min-width: 0;
    gap: 0.25rem;
    font-size: 0.75rem;
  }
</style>
