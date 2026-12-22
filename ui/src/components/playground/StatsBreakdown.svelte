<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import type { GenerationStats, PhaseStats } from "../../lib/types";
  import { formatDuration, formatSpeed } from "../../lib/format";
  import { DETAIL_TOOLTIP, PHASE_LABEL, PHASE_TOOLTIP, phaseValueTooltip, type PhaseKind } from "../../lib/statsTooltips";

  /**
   * The expert view of a turn's stats: one row per phase with tokens, time,
   * throughput and time per token, then the details a benchmark cares about
   * (cache hits, draft acceptance, time to first token, context use, stop
   * reason). Backend-reported values are exact; browser measurements and the
   * reasoning/response split carry a ~.
   */
  interface Props {
    stats: GenerationStats;
    /** Tool executions represented by an aggregated agent response. */
    toolCallCount?: number;
  }

  let { stats, toolCallCount = 0 }: Props = $props();
  let contextLength = $derived(stats.contextLength);

  interface Row {
    kind: PhaseKind;
    phase: PhaseStats;
    /** Tokens the throughput was measured over, when not all of them. */
    processed?: number;
  }

  let rows = $derived.by((): Row[] => {
    const out: Row[] = [];
    const cached = stats.cachedTokens ?? 0;
    out.push({
      kind: "prompt",
      phase: stats.prompt,
      processed: stats.prompt.tokens !== undefined && cached > 0 ? stats.prompt.tokens - cached : undefined,
    });
    if (stats.reasoning && stats.answer) {
      out.push({ kind: "reasoning", phase: stats.reasoning });
      out.push({ kind: "response", phase: stats.answer });
    }
    out.push({ kind: "generation", phase: stats.generation });
    return out;
  });

  let contextUsed = $derived(
    stats.prompt.tokens !== undefined && stats.generation.tokens !== undefined
      ? stats.prompt.tokens + stats.generation.tokens
      : undefined
  );
  let hasDraft = $derived((stats.draftTokens ?? 0) > 0);
  let draftText = $derived.by(() => {
    if (!hasDraft) return "";
    let text = t("statsbreakdown.proposed", { count: stats.draftTokens!.toLocaleString(intlLocale()) });
    if (stats.draftAccepted !== undefined) {
      const rate = ((stats.draftAccepted / stats.draftTokens!) * 100).toFixed(0);
      text = t("statsbreakdown.accepted", { proposed: stats.draftTokens!.toLocaleString(intlLocale()), accepted: stats.draftAccepted.toLocaleString(intlLocale()), rate });
    }
    return text;
  });
  let approxAnywhere = $derived(
    [stats.prompt, stats.generation, stats.reasoning, stats.answer].some((p) => p && (p.approxTokens || p.approxTimings))
  );

  const tokens = (n: number | undefined, approx: boolean) =>
    n === undefined ? "–" : `${approx ? "~" : ""}${n.toLocaleString(intlLocale())}`;
  const time = (ms: number | undefined) => (ms === undefined ? "–" : formatDuration(ms, { precision: 1, subSecondMs: true }));
  // The ~ belongs to a value; a phase the backend said nothing about is just
  // a dash.
  const speed = (row: Row) => {
    if (row.phase.perSecond === undefined) return "–";
    const approx = row.phase.approxTokens || row.phase.approxTimings;
    return `${approx ? "~" : ""}${formatSpeed(row.phase.perSecond)}`;
  };
  const perToken = (row: Row) => {
    const n = row.processed ?? row.phase.tokens;
    if (n === undefined || n <= 0 || row.phase.ms === undefined) return "–";
    return `${(row.phase.ms / n).toFixed(1)} ms`;
  };
  const pct = (part: number, whole: number) => (whole > 0 ? `${((part / whole) * 100).toFixed(1)}%` : "");

  let stopReason = $derived.by(() => {
    switch (stats.finishReason) {
      case undefined:
        return undefined;
      case "stop":
        return t("statsbreakdown.end_of_turn");
      case "length":
        return t("statsbreakdown.max_tokens_reached");
      case "tool_calls":
        return t("statsbreakdown.tool_call");
      case "cancelled":
        return t("statsbreakdown.cancelled_by_you");
      default:
        return stats.finishReason;
    }
  });
</script>

<div class="text-muted-foreground mt-1 text-xs tabular-nums">
  <table class="ml-auto border-separate border-spacing-x-3 border-spacing-y-0">
    <thead>
      <tr class="text-right">
        <th class="text-left font-normal"></th>
        <th class="font-medium" title={t(DETAIL_TOOLTIP.columnTokens)}>tokens</th>
        <th class="font-medium" title={t(DETAIL_TOOLTIP.columnTime)}>{t("statsbreakdown.time")}</th>
        <th class="font-medium" title={t(DETAIL_TOOLTIP.columnSpeed)}>{t("statsbreakdown.speed")}</th>
        <th class="font-medium" title={t(DETAIL_TOOLTIP.columnPerToken)}>{t("statsbreakdown.per_token")}</th>
      </tr>
    </thead>
    <tbody>
      {#each rows as row (row.kind)}
        <tr class="text-right">
          <td class="text-left font-medium" title={t(PHASE_TOOLTIP[row.kind])}>{t(PHASE_LABEL[row.kind])}</td>
          <td title={phaseValueTooltip(row.kind, "tokens", row.phase)}>
            {tokens(row.phase.tokens, row.phase.approxTokens)}
            {#if row.processed !== undefined}
              <span class="opacity-70" title={t("statsbreakdown.prompt_tokens_that_were_not_in_the_cache_and_had_to_be_processed")}>({row.processed.toLocaleString(intlLocale())} {t("statsbreakdown.new")}</span>
            {/if}
          </td>
          <td title={phaseValueTooltip(row.kind, "time", row.phase)}>{time(row.phase.ms)}</td>
          <td title={phaseValueTooltip(row.kind, "speed", row.phase)}>{speed(row)}</td>
          <td title={phaseValueTooltip(row.kind, "perToken", row.phase)}>{perToken(row)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  <dl class="mt-1 flex flex-wrap justify-end gap-x-4 gap-y-0.5 pr-1">
    {#if stats.cachedTokens && stats.prompt.tokens}
      <div title={t(DETAIL_TOOLTIP.cached)}><dt class="inline font-medium">{t("statsbreakdown.cache")}</dt> <dd class="inline">{stats.cachedTokens.toLocaleString(intlLocale())} {t("statsbreakdown.tokens_reused")}{pct(stats.cachedTokens, stats.prompt.tokens)})</dd></div>
    {/if}
    {#if hasDraft}
      <div title={t(DETAIL_TOOLTIP.draft)}>
        <dt class="inline font-medium">{t("statsbreakdown.draft")}</dt>
        <dd class="inline">{draftText}</dd>
      </div>
    {/if}
    {#if stats.firstTokenMs !== undefined}
      <div title={t(DETAIL_TOOLTIP.firstToken)}><dt class="inline font-medium">{t("statsbreakdown.first_token")}</dt> <dd class="inline">{time(stats.firstTokenMs)}</dd></div>
    {/if}
    {#if stats.wallMs !== undefined}
      <div title={t(DETAIL_TOOLTIP.wall)}><dt class="inline font-medium">{t("statsbreakdown.wall")}</dt> <dd class="inline">{time(stats.wallMs)}</dd></div>
    {/if}
    {#if toolCallCount > 0}
      <div title={t("statsbreakdown.tool_calls_made_while_producing_this_response")}>
        <dt class="inline font-medium">{t("statsbreakdown.tool_calls")}</dt>
        <dd class="inline">{toolCallCount}</dd>
      </div>
    {/if}
    {#if contextUsed !== undefined}
      <div title={t(DETAIL_TOOLTIP.context)}>
        <dt class="inline font-medium">{t("statsbreakdown.context")}</dt>
        <dd class="inline">
          {#if contextLength}
            {contextUsed.toLocaleString(intlLocale())} / {contextLength.toLocaleString(intlLocale())} ({pct(contextUsed, contextLength)})
          {:else}
            {contextUsed.toLocaleString(intlLocale())}
          {/if}
        </dd>
      </div>
    {/if}
    {#if stopReason}
      <div title={t(DETAIL_TOOLTIP.stop)}><dt class="inline font-medium">{t("statsbreakdown.stop")}</dt> <dd class="inline">{stopReason}</dd></div>
    {/if}
  </dl>
  {#if approxAnywhere}
    <p class="mt-0.5 pr-1 text-right opacity-70" title={t("statsbreakdown.hover_any_value_marked_to_see_how_it_was_estimated")}>{t("statsbreakdown.estimated_in_the_browser_from_the_stream")}</p>
  {/if}
</div>
