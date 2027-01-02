<script lang="ts">
  import ScrollRegion from "./ScrollRegion.svelte";
  import type { Snippet } from "svelte";
  let {
    label, count, children, controls, height = "52dvh", fill = false, rowsClass = "divide-y",
  }: {
    label: string;
    count: number;
    children: Snippet;
    controls?: Snippet;
    height?: string;
    fill?: boolean;
    rowsClass?: string;
  } = $props();
</script>

<div class="min-w-0 rounded-lg border">
  <div class="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2">
    <h5 class="pb-0 text-sm font-medium">{label} <span class="text-muted-foreground">({count})</span></h5>
    {@render controls?.()}
  </div>
  <ScrollRegion {label} {height} {fill} {rowsClass} {children} />
</div>
