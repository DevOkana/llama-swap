<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import type { ActivityDiagnostics, ActivityDiagnosticValues, ActivityStatusGroup } from "../lib/types";
  import ActivityComparison, { type ComparisonRow } from "./ActivityComparison.svelte";
  import ActivityModelDots, { type ModelDot } from "./ActivityModelDots.svelte";
  import ActivitySpeedDistribution from "./ActivitySpeedDistribution.svelte";
  import ActivityTimeline, { type TimelineSeries } from "./ActivityTimeline.svelte";
  import SegmentedControl from "./SegmentedControl.svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import { niceMax } from "../lib/perfData";

  let { data, compareModels }: { data: ActivityDiagnostics; compareModels: boolean } = $props();
  type Ratio = keyof Omit<ActivityDiagnosticValues, "latency">;

  const colors = {
    cache: "var(--diagnostic-teal)",
    draft: "var(--diagnostic-purple)",
    reasoning: "var(--diagnostic-amber)",
    p50: "var(--diagnostic-teal)",
    p95: "var(--diagnostic-purple)",
    prefill: "var(--diagnostic-teal)",
    decode: "var(--diagnostic-purple)",
  };
  const statuses = $derived([
    { label: t("activitygraphs.rate_limits"), color: "var(--diagnostic-amber)" },
    { label: t("activitygraphs.client_closed"), color: "var(--diagnostic-gray)" },
    { label: t("activitygraphs.other_4xx"), color: "var(--diagnostic-purple)" },
    { label: t("activitygraphs.server_errors"), color: "var(--diagnostic-red)" },
  ]);
  const speedModes = $derived([{ label: t("activitygraphs.prefill"), key: "prefill" }, { label: t("activitygraphs.decode"), key: "decode" }] as const);
  const errorGroups = $derived([{ label: t("activitygraphs.route"), key: "routes" }, { label: t("activitygraphs.task"), key: "tasks" }] as const);

  const integer = $derived(new Intl.NumberFormat(intlLocale()));
  const decimal = $derived(new Intl.NumberFormat(intlLocale(), { maximumFractionDigits: 1 }));
  const percent = $derived(new Intl.NumberFormat(intlLocale(), { style: "percent", maximumFractionDigits: 2 }));
  const asPercent = (value: number) => value > 0 && value < 0.01 ? "<0.01%" : percent.format(value / 100);
  const asDuration = (value: number) => value >= 1000 ? `${decimal.format(value / 1000)} s` : `${integer.format(value)} ms`;
  const sampleCount = (n: number) => n === 1 ? t("activitygraphs.sample", { count: integer.format(n) }) : t("activitygraphs.samples", { count: integer.format(n) });

  let speedIndex = $state(0);
  let statusIndex = $state(0);
  const timeline = $derived({
    starts: data.buckets.map((bucket) => bucket.start),
    from: data.start,
    to: data.end,
    interval: data.bucket_seconds,
    height: 115,
  });
  const ratioCards = [
    { key: "cache", title: "activitygraphs.cache_hit_rate", subtitle: "activitygraphs.share_of_reported_input_tokens_served_from_cache", ratio: "activitygraphs.cached_ratio" },
    { key: "draft", title: "activitygraphs.speculative_decoding_acceptance", subtitle: "activitygraphs.share_of_reported_draft_tokens_the_model_kept", ratio: "activitygraphs.draft_ratio" },
    { key: "reasoning", title: "activitygraphs.reasoning_share_of_output", subtitle: "activitygraphs.share_of_reported_output_tokens_used_for_reasoning", ratio: "activitygraphs.reasoning_ratio" },
  ] as const;

  const ratioSeries = (key: Ratio, label: string): TimelineSeries[] => [{
    label,
    color: colors[key],
    values: data.buckets.map(({ [key]: ratio }) =>
      ratio.denominator ? 100 * ratio.numerator / ratio.denominator : null
    ),
  }];

  function modelRatios(card: typeof ratioCards[number]): ModelDot[] {
    return data.models.flatMap((row) => {
      const { numerator, denominator } = row[card.key];
      if (!denominator) return [];
      return [{
        model: row.model || t("activitygraphs.unknown_model"),
        first: 100 * numerator / denominator,
        detail: t(card.ratio, { numerator: integer.format(numerator), denominator: integer.format(denominator) }),
      }];
    }).sort((a, b) => b.first - a.first);
  }

  const latencySeries: TimelineSeries[] = $derived([
    { label: t("activitygraphs.median"), color: colors.p50, values: data.buckets.map((row) => row.latency?.p50_ms ?? null) },
    { label: t("activitygraphs.percentile"), color: colors.p95, values: data.buckets.map((row) => row.latency?.p95_ms ?? null) },
  ]);
  const modelDurations = $derived(data.models.flatMap((row) => {
    if (!row.latency) return [];
    const { samples, p50_ms, p95_ms } = row.latency;
    return [{
      model: row.model || t("activitygraphs.unknown_model"),
      first: p50_ms,
      second: p95_ms,
      detail: sampleCount(samples),
    }];
  }).sort((a, b) => b.second - a.second));
  const durationScale = $derived(niceMax(modelDurations[0]?.second ?? 0));

  function statusRow(group: ActivityStatusGroup): ComparisonRow {
    const counts = [0, 0, 0, 0];
    const all = Object.entries(group.errors).sort(([a], [b]) => Number(a) - Number(b));
    for (const [status, count] of all) {
      counts[status === "429" ? 0 : status === "499" ? 1 : Number(status) < 500 ? 2 : 3] += count;
    }
    const errors = counts.reduce((total, value) => total + value, 0);
    return {
      label: group.label,
      value: asPercent(100 * errors / group.requests),
      detail: t("activitygraphs.request_ratio", { errors: integer.format(errors), total: integer.format(group.requests) }) +
        (all.length ? ` · ${all.map(([code, count]) => `${code}: ${integer.format(count)}`).join(", ")}` : ""),
      bars: statuses.map((status, i) => ({ color: status.color, value: counts[i] / group.requests })),
    };
  }
  const statusRows = $derived(data[errorGroups[statusIndex].key].map(statusRow)
    .sort((a, b) => b.bars.reduce((sum, bar) => sum + bar.value, 0) - a.bars.reduce((sum, bar) => sum + bar.value, 0)));
</script>

{#snippet ratioCard(card: typeof ratioCards[number])}
  {@const models = modelRatios(card)}
  <Card.Root class="min-w-0 gap-3 p-4 sm:p-5">
    <div>
      <h2 class="pb-0 text-base font-semibold">{t(card.title)}</h2>
      <p class="text-muted-foreground mt-0.5 text-sm">{t(card.subtitle)}</p>
    </div>
    <ActivityTimeline
      {...timeline}
      emptyMessage={data.buckets.some((row) => row[card.key].denominator > 0) ? undefined : t("activitygraphs.no_token_counts_this_window")}
      label={t(card.title)}
      series={ratioSeries(card.key, t(card.title))}
      maximum={100}
      format={asPercent}
      trend="line"
      notes={data.buckets.map((row) => row[card.key].denominator
        ? t(card.ratio, { numerator: integer.format(row[card.key].numerator), denominator: integer.format(row[card.key].denominator) })
        : "")}
    />
    {#if compareModels && models.length}
      <ActivityModelDots label={t("activitygraphs.ratio_by_model", { title: t(card.title) })} valueLabel={t("activitygraphs.share")} rows={models}
        maximum={100} format={asPercent} colors={[colors[card.key]]} />
    {/if}
  </Card.Root>
{/snippet}

<div class="diagnostic-graphs grid gap-4 xl:grid-cols-2">
  {@render ratioCard(ratioCards[0])}

  <Card.Root class="min-w-0 gap-3 p-4 sm:p-5">
    <div>
      <h2 class="pb-0 text-base font-semibold">{t("activitygraphs.request_duration")}</h2>
      <p class="text-muted-foreground mt-0.5 text-sm">{t("activitygraphs.median_duration_95pct")}</p>
    </div>
    <ActivityTimeline
      {...timeline}
      emptyMessage={modelDurations.length ? undefined : t("activitygraphs.no_request_durations_were_recorded_in_this_window")}
      label={t("activitygraphs.request_duration_over_time")}
      series={latencySeries}
      format={asDuration}
      trend="band"
      notes={data.buckets.map((row) => row.latency ? sampleCount(row.latency.samples) : "")}
    />
    {#if compareModels && modelDurations.length}
      <ActivityModelDots label={t("activitygraphs.request_duration_by_model")} valueLabel={t("activitygraphs.median_p95")} rows={modelDurations}
        maximum={durationScale} format={asDuration} colors={[colors.p50, colors.p95]} />
    {/if}
  </Card.Root>

  <Card.Root class="min-w-0 gap-3 p-4 sm:p-5">
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div>
      <h2 class="pb-0 text-base font-semibold">{t("activitygraphs.speed_vs_prompt_size")}</h2>
      <p class="text-muted-foreground mt-0.5 text-sm">{t("activitygraphs.speed_distribution_uncached_tokens")}</p>
      </div>
      <SegmentedControl items={speedModes} selected={speedIndex} onSelect={(i) => speedIndex = i} />
    </div>
    {#if data.prompt_sizes.some((size) => size[speedModes[speedIndex].key].samples > 0)}
      <ActivitySpeedDistribution sizes={data.prompt_sizes} mode={speedModes[speedIndex].key} color={colors[speedModes[speedIndex].key]} />
    {:else}
      <p class="text-muted-foreground py-4 text-sm">{t("activitygraphs.no_requests_uncached_and_speed")}</p>
    {/if}
  </Card.Root>

  <Card.Root class="min-w-0 gap-3 p-4 sm:p-5">
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div>
      <h2 class="pb-0 text-base font-semibold">{t("activitygraphs.http_error_rate")}</h2>
      <p class="text-muted-foreground mt-0.5 text-sm">{t("activitygraphs.error_responses_share")}</p>
      </div>
      <SegmentedControl items={errorGroups} selected={statusIndex} onSelect={(i) => statusIndex = i} />
    </div>
    {#if statusRows.length}
      <div class="text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 text-xs">
        {#each statuses as status (status.label)}
          <span class="inline-flex items-center gap-1.5"><span class="size-2 rounded-[2px]" style:background={status.color}></span>{status.label}</span>
        {/each}
      </div>
      <ActivityComparison label={statusIndex === 0 ? t("activitygraphs.http_by_route") : t("activitygraphs.http_by_task")} rows={statusRows} scroll />
    {:else}
      <p class="text-muted-foreground py-4 text-sm">{t("activitygraphs.no_requests_this_window")}</p>
    {/if}
  </Card.Root>

  {@render ratioCard(ratioCards[1])}
  {@render ratioCard(ratioCards[2])}
</div>

<style>
  .diagnostic-graphs {
    --diagnostic-teal: #20968e;
    --diagnostic-purple: #5268d6;
    --diagnostic-amber: #d38d2e;
    --diagnostic-gray: #64748b;
    --diagnostic-red: #da645b;
  }
  :global(.dark) .diagnostic-graphs {
    --diagnostic-teal: #45b9ac;
    --diagnostic-purple: #8597fb;
    --diagnostic-amber: #efb860;
    --diagnostic-gray: #94a3b8;
    --diagnostic-red: #fb8579;
  }
</style>
