<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button/index.js";

  interface Props {
    hasCapture: boolean;
    loading: boolean;
    onclick: () => void;
  }

  let { hasCapture, loading, onclick }: Props = $props();
</script>

{#if hasCapture}
  <Button variant="outline" size="xs" {onclick} disabled={loading}>
    {loading ? "..." : t("viewcapturebutton.view")}
  </Button>
{:else}
  <span class="text-muted-foreground">-</span>
{/if}
