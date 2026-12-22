<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Input } from "$lib/components/ui/input";
  import { Textarea } from "$lib/components/ui/textarea";
  import { ChevronRight } from "@lucide/svelte";
  import { clampDefaultContext, kvTypes, type Draft } from "$lib/managerSettings";
  let { templates = $bindable(), groups, capacity = false }: { templates: Draft["templates"]; groups: string[]; capacity?: boolean } = $props();
</script>

<section class="space-y-3">
  <div class="flex items-center justify-between gap-2">
    <h5 class="font-medium">{t("settingstemplates.templates")}</h5>
  </div>
  <p class="text-xs text-muted-foreground">
    {t("settingstemplates.add_or_remove_templates_and_edit_launch_commands_in_the_configuration_")}
  </p>
  {#each templates as template (template)}
    <details class="group rounded-lg border">
      <summary class="flex cursor-pointer flex-wrap items-center gap-2 p-3 text-sm">
        <ChevronRight class="size-4 group-open:rotate-90" />
        <strong class="font-medium wrap-anywhere">{template.name || t("settingstemplates.new_template")}</strong>
        <span class="ml-auto text-xs text-muted-foreground">{t("settingstemplates.automatic_context")}{!capacity ? ` · ${template.group}` : ""}</span>
      </summary>
      <div class="grid min-w-0 gap-3 border-t p-3">
        <div class="grid gap-3 sm:grid-cols-2">
          <label>{t("settingstemplates.template_name")}<Input readonly maxlength={32} bind:value={template.name} /></label>
          {#if !capacity}<label>
            {t("settingstemplates.group")}<select
              class="h-8 min-w-0 rounded-lg border border-input bg-background px-2 text-sm"
              required
              bind:value={template.group}
            >
              {#each groups as group}<option value={group}>{group}</option>{/each}
            </select>
          </label>{/if}
        </div>
        <label>
          {t("settingstemplates.command_cmd")}<Textarea
            class="font-mono text-xs md:text-xs"
            rows={3} readonly
            required
            spellcheck={false}
            bind:value={template.cmd}
          />
        </label>
        <div class="grid gap-3 sm:grid-cols-3">
          <label>{t("settingstemplates.ttl_seconds")}<Input type="number" required min="0" bind:value={template.ttl} /></label>
          <div class="grid gap-1.5 text-xs">{t("settingstemplates.automatic_context")}<span class="text-muted-foreground">{t("settingstemplates.chosen_from_the_model_and_available_gpu_memory")}</span></div>
          <label>{t("settingstemplates.max_context")}<Input type="number" required min="512" bind:value={template.maxCtx} oninput={() => clampDefaultContext(template)} /></label>
        </div>
        <fieldset>
          <legend class="mb-2 text-xs">{t("settingstemplates.kv_types")}</legend>
          <div class="flex flex-wrap gap-3">
            {#each kvTypes as kv}
              <label class="flex items-center gap-1.5 font-mono text-xs">
                <input
                  type="checkbox"
                  class="accent-primary"
                  checked={template.kvTypes.includes(kv)}
                  onchange={(e) =>
                    (template.kvTypes = e.currentTarget.checked ? [...template.kvTypes, kv] : template.kvTypes.filter((v) => v !== kv))}
                />{kv}
              </label>
            {/each}
          </div>
        </fieldset>
      </div>
    </details>
  {/each}
</section>

<style>
  label:not(.flex) {
    display: grid;
    min-width: 0;
    gap: 0.25rem;
    font-size: 0.75rem;
  }
</style>
