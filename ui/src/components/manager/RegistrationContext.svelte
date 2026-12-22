<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { contextOptions } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
  let estimate = $derived(m.estimates[m.registrationKey]);
  let trained = $derived(estimate?.trainCtx ?? m.checkedContext);
</script>

{#if m.tpl}
  <section class="space-y-2 rounded-md border p-3 text-xs" aria-label={t("registrationcontext.context_options")}>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <strong>{t("registrationcontext.context_options")}</strong>
      {#if m.registrationKey}
        <Button size="sm" variant="outline" disabled={m.loading || m.invalid} onclick={() => m.checkContext()}>
          {t("registrationcontext.check_on_hugging_face")}
        </Button>
      {/if}
    </div>
    {#if trained}
      <p>{t("registrationcontext.gguf_training_context")} {trained.toLocaleString(intlLocale())} {t("registrationcontext.tokens_the_full_window_may_exceed_available_memory")}</p>
      {#if m.ctx > trained}<p role="alert" class="text-amber-600">{t("registrationcontext.above_the_training_context")}</p>{/if}
    {:else if trained === 0}
      <p>{t("registrationcontext.the_remote_gguf_does_not_specify_a_training_context")}</p>
    {:else if m.registrationKey}
      <p>{t("registrationcontext.check_the_remote_gguf_header_for_the_training_context_and_estimated_me")}</p>
    {:else}
      <p>{t("registrationcontext.no_hugging_face_repository_identified_only_the_template_limits_are_ava")}</p>
    {/if}
    <div class="flex flex-wrap gap-1">
      {#each contextOptions(m.tpl.maxCtx, trained ?? 0) as n}
        <Button
          size="sm"
          variant={m.ctx === n ? "default" : "outline"}
          aria-pressed={m.ctx === n}
          disabled={m.loading}
          onclick={() => {
            m.ctx = n;
            if (trained !== undefined) void m.checkContext();
          }}
        >{n.toLocaleString(intlLocale())}</Button>
      {/each}
    </div>
    <div aria-live="polite">
      {#if estimate}
        <p class:text-destructive={estimate.fit === "no"}>
          {estimate.fit === "ok" ? t("registrationcontext.fits") : estimate.fit === "tight" ? t("registrationcontext.tight") : t("registrationcontext.does_not_fit")}
          {t("registrationcontext.at")} {estimate.ctx.toLocaleString(intlLocale())} tokens · VRAM {estimate.vramGiB.toFixed(2)} GiB · RAM {estimate.ramGiB.toFixed(2)} GiB
        </p>
        {#each estimate.reasons ?? [] as reason}<p class="wrap-anywhere">{reason}</p>{/each}
      {:else if trained !== undefined}
        <p>{t("registrationcontext.check_again_to_estimate_memory_for_these_settings")}</p>
      {/if}
    </div>
  </section>
{/if}
