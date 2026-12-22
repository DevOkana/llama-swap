import { messages, type MessageKey } from "$lib/i18n/messages";
import { t } from "$lib/i18n/index.svelte.js";

/**
 * The questions offered on the empty Help page.
 *
 * These are the first thing a new user reads, so they do double duty: they
 * show that the agent answers questions about *this* server, and they name
 * features most people never find. Someone who does not know llama-swap can
 * run several models at once, or resolve one model ID to a different model per
 * request, will never think to ask -- so the list asks for them.
 *
 * Two rules for editing:
 *
 *   1. Every question must be answerable from `docs/kb/` or the running
 *      config. A suggestion the agent cannot answer teaches the reader that
 *      Help does not work, which is worse than offering nothing. The comment
 *      above each group names the article that answers it.
 *   2. Keep them short enough to read at a glance -- roughly two lines in the
 *      button at a narrow width.
 *   3. Add new questions at the end. Each one is shown with its position in
 *      this list ("#12."), so inserting in the middle renumbers everything
 *      after it and the number someone wrote down stops meaning what it did.
 */
const suggestionKeys = [
  // The running config, read through config__get_config.
  "docssuggestions.question_1",
  "docssuggestions.question_2",
  "docssuggestions.question_3",

  // guides/routing/groups-and-matrix, guides/routing/profiles-and-selectors
  "docssuggestions.question_4",
  "docssuggestions.question_5",
  "docssuggestions.question_6",

  // guides/model-runtime/ttl-and-unloading, .../troubleshooting-model-wont-load
  "docssuggestions.question_7",
  "docssuggestions.question_8",

  // guides/connectivity/remote-peers, examples/peers-and-multi-host
  "docssuggestions.question_9",

  // guides/operations/startup-preloading-and-hooks
  "docssuggestions.question_10",

  // guides/routing/capacity-and-queues
  "docssuggestions.question_11",

  // guides/api-integration/filters-and-request-rewriting
  "docssuggestions.question_12",

  // guides/configuration/macros
  "docssuggestions.question_13",

  // guides/api-integration/api-keys-and-auth
  "docssuggestions.question_14",

  // guides/model-runtime/capabilities-and-model-listings
  "docssuggestions.question_15",

  // guides/model-runtime/client-compatibility-and-loading-feedback
  "docssuggestions.question_16",

  // guides/operations/observability-storage-and-activity
  "docssuggestions.question_17",

  // guides/api-integration/mcp-endpoint
  "docssuggestions.question_18",

  // guides/operations/tailcat
  "docssuggestions.question_19",

  // guides/operations/container-security
  "docssuggestions.question_20",

  // guides/model-runtime/writing-cmd
  "docssuggestions.question_21",
  "docssuggestions.question_22",
  "docssuggestions.question_23",
  "docssuggestions.question_24",
  "docssuggestions.question_25",
  "docssuggestions.question_26",

  // guides/model-runtime/ttl-and-unloading
  "docssuggestions.question_27",
  "docssuggestions.question_28",
  "docssuggestions.question_29",
  "docssuggestions.question_30",

  // guides/model-runtime/capabilities-and-model-listings,
  // guides/model-runtime/client-compatibility-and-loading-feedback
  "docssuggestions.question_31",
  "docssuggestions.question_32",
  "docssuggestions.question_33",

  // guides/model-runtime/troubleshooting-model-wont-load,
  // guides/connectivity/proxy-timeouts
  "docssuggestions.question_34",
  "docssuggestions.question_35",
  "docssuggestions.question_36",

  // guides/routing/groups-and-matrix
  "docssuggestions.question_37",
  "docssuggestions.question_38",
  "docssuggestions.question_39",

  // guides/routing/capacity-and-queues
  "docssuggestions.question_40",
  "docssuggestions.question_41",

  // guides/routing/profiles-and-selectors
  "docssuggestions.question_42",
  "docssuggestions.question_43",
  "docssuggestions.question_44",

  // guides/connectivity/remote-peers, examples/peers-and-multi-host
  "docssuggestions.question_45",
  "docssuggestions.question_46",
  "docssuggestions.question_47",

  // guides/connectivity/upstream-passthrough
  "docssuggestions.question_48",

  // guides/api-integration/api-keys-and-auth
  "docssuggestions.question_49",
  "docssuggestions.question_50",

  // guides/api-integration/filters-and-request-rewriting
  "docssuggestions.question_51",
  "docssuggestions.question_52",
  "docssuggestions.question_53",

  // guides/api-integration/mcp-endpoint
  "docssuggestions.question_54",
  "docssuggestions.question_55",

  // guides/configuration/macros
  "docssuggestions.question_56",
  "docssuggestions.question_57",

  // guides/operations/startup-preloading-and-hooks
  "docssuggestions.question_58",
  "docssuggestions.question_59",

  // guides/operations/observability-storage-and-activity
  "docssuggestions.question_60",
  "docssuggestions.question_61",

  // guides/operations/tailcat
  "docssuggestions.question_62",
  "docssuggestions.question_63",

] as const satisfies readonly MessageKey[];

export const DOCS_SUGGESTIONS = suggestionKeys.map((key) => messages[key].en);

export function suggestionLabel(suggestion: DocsSuggestion): string {
  const key = suggestionKeys[suggestion.number - 1];
  return key ? t(key) : suggestion.question;
}


/** How many suggestions the Help page shows at once. */
export const SUGGESTION_COUNT = 4;

/** One question, with the number it is shown under. */
export interface DocsSuggestion {
  /** Its position in the pool, from 1. Shown to the reader as "#12.". */
  number: number;
  question: string;
}

/**
 * The pool, numbered. The number is the question's place in the list, so it
 * names a specific topic rather than a slot on screen: four are shown at a
 * time, and "#12" is the same question every time it comes up.
 */
export const NUMBERED_SUGGESTIONS: DocsSuggestion[] = DOCS_SUGGESTIONS.map((question, index) => ({
  number: index + 1,
  question,
}));

/**
 * Draws suggestions at random, without repeats, in ascending order.
 *
 * The draw is what makes the list a tour: a reader who comes back, or clears
 * the chat, is shown a different corner of llama-swap rather than the same
 * four questions they already decided they did not need. The order is not part
 * of that -- four numbers going up read as a list, the same four shuffled read
 * as a mistake -- so the randomness picks which questions, not where they sit.
 */
export function pickSuggestions(
  count: number = SUGGESTION_COUNT,
  pool: DocsSuggestion[] = NUMBERED_SUGGESTIONS,
): DocsSuggestion[] {
  const shuffled = [...pool];
  // Fisher-Yates. Sorting by a random comparator is the tempting one-liner and
  // it is not a uniform shuffle.
  for (let i = shuffled.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [shuffled[i], shuffled[j]] = [shuffled[j], shuffled[i]];
  }
  return shuffled.slice(0, Math.max(0, count)).sort((a, b) => a.number - b.number);
}
