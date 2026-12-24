<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { onDestroy } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import CapabilityChecks from "./CapabilityChecks.svelte";
  import { capabilityFieldLabels } from "$lib/capabilities";
  import { capabilityNames, detectCapabilities, type CapabilityName, type Detected } from "$lib/detectCapabilities";
  import { useManager } from "$lib/managerStore.svelte";
  import { capabilityField, fieldLabel, sourceFields } from "$lib/modelEditor";

  interface Props {
    id: string;
    draft: Record<string, string>;
    disabled?: boolean;
  }

  let { id, draft = $bindable(), disabled = false }: Props = $props();
  const m = useManager();
  let step = $state<CapabilityName>();
  let asking = $state<AbortController>();
  let detected = $state<Detected>();
  let failure = $state("");
  let warning = $state("");
  onDestroy(() => asking?.abort());

  const list = (on: boolean) =>
    capabilityNames.filter((name) => detected?.[name] === on).map((name) => t(capabilityFieldLabels[name])).join(", ");

  async function ask() {
    const controller = new AbortController();
    asking = controller;
    detected = undefined;
    failure = "";
    try {
      const found = await detectCapabilities(id, { signal: controller.signal, onStep: (name) => (step = name) });
      for (const name of capabilityNames) {
        if (found[name] !== undefined) draft[capabilityField(name)] = String(found[name]);
      }
      detected = found;
    } catch (error) {
      if (!controller.signal.aborted) failure = error instanceof Error ? error.message : String(error);
    } finally {
      asking = step = undefined;
    }
  }

  // The repository only adds abilities: it cannot tell that one is missing.
  function read() {
    return m.readProfile({ id, source: (draft[sourceFields.repo] ?? "").trim() }, (profile) => {
      warning = profile.warning ?? "";
      for (const name of profile.capabilities) draft[capabilityField(name)] = "true";
      if (profile.source.repo) {
        draft[sourceFields.repo] = profile.source.repo;
        draft[sourceFields.tags] = (profile.source.tags ?? []).join(", ");
      }
    });
  }
</script>

<fieldset disabled={disabled || !!asking} class="grid min-w-0 gap-3 border-t pt-3">
  <legend class="pr-3 font-semibold">{t("capabilityfields.what_the_model_can_do")}</legend>
  <CapabilityChecks
    checked={(name) => draft[capabilityField(name)] === "true"}
    toggle={(name, on) => (draft[capabilityField(name)] = String(on))}
  />
  <p class="text-xs text-muted-foreground">{t("capabilityfields.found_on_load")}</p>
  {#if sourceFields.repo in draft}
    <div class="flex flex-wrap items-end gap-2">
      <label class="grid min-w-44 flex-1 gap-1 text-xs">{fieldLabel(sourceFields.repo)}<Input bind:value={draft[sourceFields.repo]} placeholder="owner/repository" /></label>
      <Button type="button" variant="outline" onclick={read}>{t("capabilityfields.read_repository")}</Button>
    </div>
    <label class="grid gap-1 text-xs">{fieldLabel(sourceFields.tags)}<Input bind:value={draft[sourceFields.tags]} /></label>
    {#if warning}<p role="alert" class="text-xs text-destructive">{t("capabilityfields.repository_not_read")} {warning}</p>{/if}
  {/if}
</fieldset>
<div class="space-y-2">
  {#if asking}
    <Button type="button" variant="outline" onclick={() => asking?.abort()}>{t("capabilityfields.stop_asking")}</Button>
  {:else}
    <Button type="button" variant="outline" {disabled} onclick={ask}>{t("capabilityfields.ask_the_model")}</Button>
  {/if}
  <div aria-live="polite" class="text-xs text-muted-foreground">
    {#if asking}
      <p>{t("capabilityfields.checking")} {step ? t(capabilityFieldLabels[step]) : ""}</p>
    {:else if detected}
      <p>{t("capabilityfields.confirmed")} {list(true) || t("modeleditor.none")}. {t("capabilityfields.not_confirmed")} {list(false) || t("modeleditor.none")}.</p>
    {:else}
      <p>{t("capabilityfields.ask_help")}</p>
    {/if}
  </div>
  {#if failure}<p role="alert" class="text-xs text-destructive">{t("capabilityfields.could_not_ask")} {failure}</p>{/if}
</div>
