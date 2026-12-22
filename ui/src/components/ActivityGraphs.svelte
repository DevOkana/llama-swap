<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import type { ActivityOverview } from "../lib/types";
  import ActivityTimeline, { type TimelineOverlay, type TimelineSeries } from "./ActivityTimeline.svelte";
  import ActivityModelUsage from "./ActivityModelUsage.svelte";
  import ActivityTokenHeatmap from "./ActivityTokenHeatmap.svelte";
  import SegmentedControl from "./SegmentedControl.svelte";
  import { tokenRate } from "../lib/activityRate";
  import * as Card from "$lib/components/ui/card/index.js";

  let { overview, showModelBreakdown = true }: { overview: ActivityOverview; showModelBreakdown?: boolean } = $props();

  const colors = {
    prompt: "var(--activity-prompt)",
    cache: "var(--activity-cache)",
    output: "var(--activity-output)",
    requests: "var(--activity-requests)",
    errors: "var(--activity-errors)",
  };
  const compact = $derived(new Intl.NumberFormat(intlLocale(), { notation: "compact", maximumFractionDigits: 2 }));
  const number = $derived(new Intl.NumberFormat(intlLocale()));
  const usageModes = $derived([{ label: t("activitygraphs.totals") }, { label: t("activitygraphs.tokens_sec") }]);
  let usageMode = $state(0);
  const totals = $derived(overview.models.reduce((sum, model) => ({
    requests: sum.requests + model.requests,
    errors: sum.errors + model.http_errors,
    prompt: sum.prompt + model.input_tokens,
    output: sum.output + model.output_tokens,
    cache: sum.cache + model.cache_tokens,
  }), { requests: 0, errors: 0, prompt: 0, output: 0, cache: 0 }));
  const summary = $derived([
    { label: t("activitygraphs.requests"), value: totals.requests, color: colors.requests, caption: totals.errors === 1 ? t("activitygraphs.http_error", { count: number.format(totals.errors) }) : t("activitygraphs.http_error_count", { count: number.format(totals.errors) }) },
    { label: t("activitygraphs.input_tokens"), value: totals.prompt, color: colors.prompt, caption: t("activitygraphs.cached_caption") },
    { label: t("activitygraphs.cached_tokens"), value: totals.cache, color: colors.cache, caption: t("activitygraphs.reused_caption") },
    { label: t("activitygraphs.output_tokens"), value: totals.output, color: colors.output, caption: t("activitygraphs.generated_caption") },
  ]);

  const starts = $derived(overview.buckets.map((bucket) => bucket.start));
  const bucketLabels: Record<number, string> = $derived({
    300: t("activitygraphs.five_minutes"),
    1800: t("activitygraphs.thirty_minutes"),
    3600: t("activitygraphs.hour"),
    10800: t("activitygraphs.three_hours"),
    86400: t("activitygraphs.day"),
  });
  const bucketLabel = $derived(bucketLabels[overview.bucket_seconds] ?? t("activitygraphs.minutes", { count: overview.bucket_seconds / 60 }));
  const formatThroughput = (value: number) => `${compact.format(value)} t/s`;

  const tokenSeries: TimelineSeries[] = $derived([
    {
      label: t("activitygraphs.uncached_input"), color: colors.prompt,
      values: overview.buckets.map((b) => usageMode
        ? tokenRate(b.timed_input_tokens, b.prompt_ms)
        : b.input_tokens - b.cache_tokens),
    },
    {
      label: t("activitygraphs.output"), color: colors.output,
      values: overview.buckets.map((b) => usageMode ? tokenRate(b.timed_output_tokens, b.decode_ms) : b.output_tokens),
    },
  ]);
  const cacheHitRate: TimelineOverlay = $derived({
    label: t("activitygraphs.cache_hit_rate"), color: colors.cache,
    values: overview.buckets.map((b) => b.input_tokens > 0 ? 100 * b.cache_tokens / b.input_tokens : null),
  });
  const requestSeries: TimelineSeries[] = $derived([
    { label: t("activitygraphs.requests_without_http_errors"), color: colors.requests, values: overview.buckets.map((b) => b.requests - b.http_errors) },
    { label: t("activitygraphs.http_errors"), color: colors.errors, values: overview.buckets.map((b) => b.http_errors) },
  ]);
</script>

<div class="activity-graphs space-y-4">
  <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
    {#each summary as metric (metric.label)}
      <Card.Root class="gap-0 p-3.5 sm:p-4">
        <div class="text-muted-foreground flex items-center gap-2 text-xs font-medium sm:text-sm">
          <span class="size-2 shrink-0 rounded-full" style:background={metric.color}></span>{metric.label}
        </div>
        <div class="mt-1 text-2xl font-semibold tracking-tight tabular-nums" title={number.format(metric.value)}>{metric.color === colors.requests ? number.format(metric.value) : compact.format(metric.value)}</div>
        <div class="text-muted-foreground mt-0.5 text-xs">{metric.caption}</div>
      </Card.Root>
    {/each}
  </div>

  <div class="grid gap-4" class:xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]={showModelBreakdown}>
    <Card.Root class="gap-4 p-4 sm:p-5">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 class="pb-0 text-base font-semibold">{t("activitygraphs.token_usage")}</h2>
          <p class="text-muted-foreground mt-0.5 text-sm">
            {usageMode ? t("activitygraphs.tokens_per_second") : t("activitygraphs.tokens_per", { period: bucketLabel })}
          </p>
        </div>
        <SegmentedControl items={usageModes} selected={usageMode} onSelect={(i) => usageMode = i} />
      </div>
      <ActivityTimeline
        label={usageMode ? t("activitygraphs.token_throughput_by_time") : t("activitygraphs.token_usage_by_time")}
        {starts}
        from={overview.start}
        to={overview.end}
        interval={overview.bucket_seconds}
        series={tokenSeries}
        format={usageMode ? formatThroughput : undefined}
        trend={usageMode ? "line" : undefined}
        overlay={usageMode ? undefined : cacheHitRate}
        notes={overview.buckets.map((b) => t("activitygraphs.cached_input", { count: number.format(b.cache_tokens) }))}
        height={172}
        emptyMessage={totals.requests === 0 ? t("activitygraphs.no_activity_for_this_time_window") : undefined}
      />
    </Card.Root>
    {#if showModelBreakdown}
      <ActivityModelUsage models={overview.models} />
    {/if}
  </div>

  <div class="grid items-start gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
    <ActivityTokenHeatmap {overview} />

    <Card.Root class="min-w-0 gap-4 p-4 sm:p-5">
      <div>
        <h2 class="pb-0 text-base font-semibold">{t("activitygraphs.request_volume")}</h2>
        <p class="text-muted-foreground mt-0.5 text-sm">{t("activitygraphs.requests_per")} {bucketLabel}</p>
      </div>
      <ActivityTimeline label={t("activitygraphs.request_volume_by_time")} {starts} from={overview.start} to={overview.end} interval={overview.bucket_seconds} series={requestSeries} height={125} />
    </Card.Root>
  </div>
</div>

<style>
  .activity-graphs {
    --activity-prompt: #5268d6;
    --activity-cache: #20968e;
    --activity-output: #e4a449;
    --activity-requests: #6082c6;
    --activity-errors: #da645b;
  }
  :global(.dark) .activity-graphs {
    --activity-prompt: #8597fb;
    --activity-cache: #45b9ac;
    --activity-output: #efb860;
    --activity-requests: #7ca1ee;
    --activity-errors: #fb8579;
  }
</style>
