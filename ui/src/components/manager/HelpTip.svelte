<script lang="ts">
  import { CircleHelp } from "@lucide/svelte";
  import * as Tooltip from "$lib/components/ui/tooltip";
  let { text }: { text: string } = $props();
</script>

<Tooltip.Provider>
  <Tooltip.Root>
    <Tooltip.Trigger type="button" aria-label={text} class="inline-flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:text-foreground focus-visible:outline-ring">
      <CircleHelp class="size-4" />
    </Tooltip.Trigger>
    <Tooltip.Content class="max-w-[min(20rem,80vw)]">{text}</Tooltip.Content>
  </Tooltip.Root>
</Tooltip.Provider>
