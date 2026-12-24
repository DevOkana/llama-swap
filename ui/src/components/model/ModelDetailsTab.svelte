<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import type { Model } from "../../lib/types";
  import { capabilityLabels } from "../../lib/capabilities";
  import * as Card from "$lib/components/ui/card/index.js";
  import SourceTags from "../SourceTags.svelte";
  import Tag from "../Tag.svelte";

  interface Props {
    model: Model;
  }

  let { model }: Props = $props();

  let capabilities = $derived.by(() => {
    const caps = model?.capabilities ?? {};
    return Object.entries(caps).filter(([, v]) => v);
  });
</script>

<Card.Root class="shrink-0 gap-0 overflow-hidden py-0">
  <Card.Header class="border-b px-4 py-2">
    <Card.Title class="text-sm font-semibold">{t("modeldetailstab.capabilities")}</Card.Title>
  </Card.Header>
  <Card.Content class="p-3">
    {#if capabilities.length === 0}
      <span class="text-muted-foreground text-sm">{t("modeldetailstab.no_capabilities_reported")}</span>
    {:else}
      <div class="flex flex-wrap gap-1.5">
        {#each capabilities as [key] (key)}
          <Tag>{capabilityLabels[key] ? t(capabilityLabels[key]) : key}</Tag>
        {/each}
      </div>
    {/if}
  </Card.Content>
</Card.Root>
{#if model.source?.repo || model.source?.tags?.length}
  <Card.Root class="mt-3 shrink-0 gap-0 overflow-hidden py-0">
    <Card.Header class="border-b px-4 py-2">
      <Card.Title class="text-sm font-semibold">{t("modeldetailstab.from_its_repository")}</Card.Title>
    </Card.Header>
    <Card.Content class="space-y-2 p-3">
      {#if model.source.repo}
        <a class="block text-sm wrap-anywhere underline" href={`https://huggingface.co/${model.source.repo}`} target="_blank" rel="noopener noreferrer">{model.source.repo}</a>
      {/if}
      {#if model.source.tags?.length}<SourceTags tags={model.source.tags} />{/if}
    </Card.Content>
  </Card.Root>
{/if}
