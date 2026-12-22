import { t } from "$lib/i18n/index.svelte.js";
import type { MessageKey } from "$lib/i18n/messages";
import type { PhaseStats } from "./types";

/** The phases a stats line can describe. */
export type PhaseKind = "prompt" | "reasoning" | "response" | "generation";

export type PhaseMetric = "tokens" | "time" | "speed" | "perToken";

export const PHASE_LABEL: Record<PhaseKind, MessageKey> = {
  prompt: "statstooltips.label_0",
  reasoning: "statstooltips.label_1",
  response: "statstooltips.label_2",
  generation: "statstooltips.label_3",
};

/** One-line description of a phase, for its row label. */
export const PHASE_TOOLTIP: Record<PhaseKind, MessageKey> = {
  prompt: "statstooltips.label_4",
  reasoning: "statstooltips.label_5",
  response: "statstooltips.label_6",
  generation: "statstooltips.label_7",
};

const SPLIT_NOTE =
  "statstooltips.split_note";
const CHUNK_NOTE = "statstooltips.chunk_note";
const BROWSER_NOTE = "statstooltips.browser_note";

/** Tooltip for one value of a phase, explaining what it measures and how. */
export function phaseValueTooltip(kind: PhaseKind, metric: PhaseMetric, phase: PhaseStats): string {
  const approxSpeed = phase.approxTokens || phase.approxTimings;
  switch (metric) {
    case "tokens":
      switch (kind) {
        case "prompt":
          return t("statstooltips.prompt_tokens_everything_sent_to_the_model_for_this_turn_system_prompt_hist");
        case "reasoning":
          return t("statstooltips.reasoning_tokens_produced_before_the_response") + (phase.approxTokens ? t(SPLIT_NOTE) : "");
        case "response":
          return t("statstooltips.response_tokens_the_visible_reply") + (phase.approxTokens ? t(SPLIT_NOTE) : "");
        case "generation":
          return t("statstooltips.generated_tokens_reasoning_and_response_together") + (phase.approxTokens ? t(CHUNK_NOTE) : "");
      }
      break;
    case "time":
      switch (kind) {
        case "prompt":
          return phase.approxTimings
            ? t("statstooltips.time_to_first_token_measured_in_the_browser_covers_queueing_model_loading_a")
            : t("statstooltips.prefill_time_how_long_the_backend_took_to_process_the_prompt_tokens_that_we");
        case "reasoning":
          return t("statstooltips.reasoning_time_from_the_first_reasoning_token_to_the_first_response_token") + (phase.approxTimings ? t(BROWSER_NOTE) : "");
        case "response":
          return t("statstooltips.response_time_from_the_first_response_token_to_the_last_one") + (phase.approxTimings ? t(BROWSER_NOTE) : "");
        case "generation":
          return phase.approxTimings
            ? t("statstooltips.generation_time_from_the_first_to_the_last_streamed_token_measured_in_the_b")
            : t("statstooltips.generation_time_how_long_the_backend_spent_producing_tokens_reasoning_and_r");
      }
      break;
    case "speed":
      switch (kind) {
        case "prompt":
          return (
            t("statstooltips.prefill_speed_prompt_tokens_processed_per_second_counting_only_the_tokens_n") +
            (phase.approxTimings ? t("statstooltips.based_on_the_browser_measured_time_to_first_token") : "")
          );
        case "reasoning":
          return t("statstooltips.reasoning_speed_reasoning_tokens_generated_per_second") + (approxSpeed ? t("statstooltips.derived_from_estimated_values") : "");
        case "response":
          return t("statstooltips.response_speed_reply_tokens_generated_per_second") + (approxSpeed ? t("statstooltips.derived_from_estimated_values") : "");
        case "generation":
          return t("statstooltips.generation_speed_tokens_generated_per_second_over_the_whole_turn") + (approxSpeed ? t("statstooltips.derived_from_estimated_values") : "");
      }
      break;
    case "perToken":
      return kind === "prompt"
        ? t("statstooltips.average_time_to_process_one_prompt_token_that_was_not_served_from_the_cache")
        : t("statstooltips.average_time_to_generate_one_token_the_inverse_of_the_speed");
  }
  return "";
}

/** Tooltips for the details under the stats table. */
export const DETAIL_TOOLTIP = {
  cached:
    "statstooltips.label_8",
  draft:
    "statstooltips.label_9",
  firstToken:
    "statstooltips.label_10",
  wall: "statstooltips.label_11",
  context:
    "statstooltips.label_12",
  stop: "statstooltips.label_13",
  waiting: "statstooltips.label_14",
  columnTokens: "statstooltips.label_15",
  columnTime: "statstooltips.label_16",
  columnSpeed: "statstooltips.label_17",
  columnPerToken: "statstooltips.label_18",
} as const;
