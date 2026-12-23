<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import type { Model } from "../lib/types";
  import { pausedModels, setInferencePaused } from "../stores/api";
  import { Loader2, Lock, LockOpen } from "@lucide/svelte";

  let { model }: { model: Model } = $props();

  let pending = $state(false);
  let locked = $derived($pausedModels[model.id] === true);

  async function toggle(): Promise<void> {
    pending = true;
    try {
      await setInferencePaused(!locked, model.id);
    } catch (e) {
      console.error(e);
    } finally {
      pending = false;
    }
  }
</script>

<button
  type="button"
  class="text-muted-foreground hover:bg-accent hover:text-accent-foreground flex size-7 shrink-0 items-center justify-center rounded-md disabled:opacity-50"
  onclick={toggle}
  disabled={pending}
  title={t(locked ? "modellockbutton.unlock" : "modellockbutton.lock")}
  aria-label={t(locked ? "modellockbutton.unlock_model" : "modellockbutton.lock_model", { model: model.id })}
>
  {#if pending}
    <Loader2 class="size-4 animate-spin" />
  {:else if locked}
    <Lock class="size-4" />
  {:else}
    <LockOpen class="size-4" />
  {/if}
</button>
