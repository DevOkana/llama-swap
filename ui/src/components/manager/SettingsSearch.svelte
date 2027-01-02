<script lang="ts">
  import { Input } from "$lib/components/ui/input";
  import { t } from "$lib/i18n/index.svelte.js";

  let { query = $bindable(), files = false }: { query: string; files?: boolean } = $props();
  const label = $derived(t(files ? "settings.search_files" : "activitymodelfilter.search_models"));
</script>

<Input type="search" class="max-w-sm" aria-label={label} placeholder={label} bind:value={query}
  onkeydown={(event) => { if (event.key === "Enter") event.preventDefault(); }} />
