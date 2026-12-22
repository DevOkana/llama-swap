<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { bytes } from "$lib/manager";
  let { freeBytes, totalBytes, margin, showUsed = false }: {
    freeBytes: number;
    totalBytes: number;
    margin?: number;
    showUsed?: boolean;
  } = $props();
</script>

{#if totalBytes <= 0}
  <span class="text-xs text-muted-foreground">{t("storagemeter.capacity_unavailable")}</span>
{:else}
<span class="text-xs tabular-nums">
  {t(showUsed ? "storagemeter.used" : "storagemeter.free", { amount: bytes(showUsed ? totalBytes - freeBytes : freeBytes), total: bytes(totalBytes) })}{margin === undefined ? "" : t("storagemeter.reserved", { margin })}
</span>

  <span class="mt-2 block h-1.5 overflow-hidden rounded-full bg-muted">
    <span class="block h-full bg-foreground/60" style:width={100 * (1 - freeBytes / totalBytes) + "%"}></span>
  </span>
{/if}
