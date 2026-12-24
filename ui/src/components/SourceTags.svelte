<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import Tag from "./Tag.svelte";

  let { tags }: { tags: string[] } = $props();
</script>

<ul class="flex flex-wrap gap-1.5" aria-label={t("sourcetags.repository_tags")}>
  {#each tags as tag (tag)}
    <li class="max-w-full"><Tag class="block truncate font-normal">{tag}</Tag></li>
  {/each}
</ul>
