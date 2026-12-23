<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import type { Model } from "../lib/types";
  import { pendingLoads, onToggleLoad } from "../stores/modelLoad";
  import { inferencePaused, pausedModels } from "../stores/api";
  import { Play, PowerOff, Loader2 } from "@lucide/svelte";

  interface Props {
    model: Model;
    /** "md" for list rows (size-7), "sm" for the detail header (size-5). */
    size?: "md" | "sm";
  }

  let { model, size = "md" }: Props = $props();

  let btnSize = $derived(size === "sm" ? "size-5 rounded-sm" : "size-7 rounded-md");
  let iconSize = $derived(size === "sm" ? "size-3.5" : "size-4");
  let busy = $derived(model.state === "starting" || model.state === "stopping");
  // Loading is rejected while inference is locked; unloading still works.
  let locked = $derived($inferencePaused || $pausedModels[model.id] === true);
  let lockedLoad = $derived(locked && model.state !== "ready");
</script>

<button
  type="button"
  class="text-muted-foreground hover:bg-accent hover:text-accent-foreground flex {btnSize} shrink-0 items-center justify-center disabled:opacity-50"
  title={lockedLoad ? t($pausedModels[model.id] === true ? "modelloadbutton.model_is_locked" : "modelloadbutton.inference_is_paused") : model.state === "ready" ? t("modelloadbutton.unload") : $pendingLoads[model.id] ? t("modelloadbutton.cancel") : t("modelloadbutton.load")}
  aria-label={model.state === "ready" ? t("modelloadbutton.unload_model") : t("modelloadbutton.load_model")}
  disabled={busy || lockedLoad}
  onclick={() => onToggleLoad(model)}
>
  {#if $pendingLoads[model.id] && model.state === "stopped"}
    <Loader2 class="{iconSize} animate-spin" />
  {:else if model.state === "ready"}
    <PowerOff class={iconSize} />
  {:else if busy}
    <Loader2 class="{iconSize} animate-spin" />
  {:else}
    <Play class={iconSize} />
  {/if}
</button>
