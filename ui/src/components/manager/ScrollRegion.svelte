<script lang="ts">
  import type { Snippet } from "svelte";
  let { label, children, height, rowsClass = "divide-y" }: {
    label: string;
    children: Snippet;
    height: string;
    rowsClass?: string;
  } = $props();
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users need a scroll target even when rows contain no controls.) -->
<div role="region" aria-label={label} tabindex="0" style:max-height={height.endsWith("dvh") ? "max(10rem, " + height + ")" : height}
  class={["min-w-0 overflow-auto rounded-b-lg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring", rowsClass]}>
  {@render children()}
</div>
