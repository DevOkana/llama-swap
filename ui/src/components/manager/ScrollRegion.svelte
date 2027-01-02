<script lang="ts">
  import type { Snippet } from "svelte";
  let { label, children, height, fill = false, rowsClass = "divide-y" }: {
    label: string;
    children: Snippet;
    height: string;
    // Use the free height of the page instead of a fixed share of the window.
    fill?: boolean;
    rowsClass?: string;
  } = $props();

  const helpButtonRoom = 64;
  const phoneWidth = 640;
  let region: HTMLDivElement;
  let free = $state<number>();
  let phone = $state(false);
  const base = $derived(height.endsWith("dvh") ? `max(10rem, ${height})` : height);
  const maxHeight = $derived(!fill || free === undefined ? base : `max(${phone ? base : "16rem"}, ${free}px)`);

  $effect(() => {
    const page = fill ? region.closest<HTMLElement>("[data-fill-page]") : null;
    let pane = page?.parentElement;
    while (pane && !/auto|scroll/.test(getComputedStyle(pane).overflowY)) pane = pane.parentElement;
    if (!page || !pane) return;
    const scroller = pane;
    let frame = 0;
    const measure = () => {
      const { paddingTop, paddingBottom } = getComputedStyle(scroller);
      const room = scroller.clientHeight - parseFloat(paddingTop) - parseFloat(paddingBottom) - helpButtonRoom;
      phone = scroller.clientWidth < phoneWidth;
      free = Math.max(0, Math.floor(room - page.offsetHeight + region.offsetHeight));
    };
    const observer = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(measure);
    });
    observer.observe(page);
    observer.observe(scroller);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  });
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users need a scroll target even when rows contain no controls.) -->
<div bind:this={region} role="region" aria-label={label} tabindex="0" style:max-height={maxHeight}
  class={["min-w-0 overflow-auto rounded-b-lg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring", rowsClass]}>
  {@render children()}
</div>
