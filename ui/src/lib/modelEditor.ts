import { capabilityFieldLabels } from "./capabilities";
import type { CapabilityName } from "./detectCapabilities";
import { gpuName } from "./gpuNames";
import type { MessageKey } from "$lib/i18n/messages";
import { t, intlLocale } from "$lib/i18n/index.svelte.js";
export type ReplicaSetting = { value?: number; source: "manual" | "measured" | "detected" | "pending" | "automatic" };

export type EditForm = {
  contextRAMFlags?: boolean;
  replicaSettings?: Record<string, ReplicaSetting>;
  id: string;
  base: string;
  values: Record<string, string>;
  choices: Record<string, string[]>;
  divergent?: string[];
};

export type EditReview = {
  preview: string;
  memory?: { vram: number; ram: number; fit: string; ctx: number; train: number } | null;
};

export const sections = [
  ["modeleditor.section_details", ["name", "unlisted", "description", "aliases", "reasoningOffAliases"]],
  ["modeleditor.section_routing_and_limits", ["group", "ttl", "evictCost", "concurrencyLimit", "threads"]],
  ["modeleditor.section_startup_flags", ["template", "context", "cacheK", "cacheV", "layers", "reasoning", "projector"]],
] as const;

export const sourceFields = { repo: "source.repo", tags: "source.tags" } as const;
export const capabilityField = (name: CapabilityName) => `capabilities.${name}`;

export const labels: Record<string, MessageKey> = {
  name: "modeleditor.field_display_name",
  description: "modeleditor.field_description",
  aliases: "modeleditor.field_aliases_comma_separated",
  reasoningOffAliases: "modeleditor.field_names_with_reasoning_off_comma_separated",
  unlisted: "modeleditor.field_visibility",
  group: "modeleditor.field_group",
  ttl: "modeleditor.field_idle_timeout_seconds",
  evictCost: "modeleditor.field_eviction_cost",
  concurrencyLimit: "modeleditor.field_concurrent_requests",
  threads: "modeleditor.field_omp_num_threads",
  context: "modeleditor.field_context_tokens",
  template: "modeleditor.field_template",
  cacheK: "modeleditor.field_key_cache",
  cacheV: "modeleditor.field_value_cache",
  layers: "modeleditor.field_gpu_layers",
  reasoning: "modeleditor.field_reasoning",
  projector: "modeleditor.field_vision_projector",
  [sourceFields.repo]: "modeleditor.field_source_repository",
  [sourceFields.tags]: "modeleditor.field_repository_tags",
  ...Object.fromEntries(Object.entries(capabilityFieldLabels).map(([name, label]) => [`capabilities.${name}`, label])),
};

export const placement = {
  single: "placement.singleMiB",
  replicas: "placement.maxReplicas",
  queue: "placement.replicaQueueThreshold",
  replicaTTL: "placement.replicaTTLSeconds",
  savings: "placement.replicaMinSavingsSeconds",
  early: "placement.replicaProactiveRequests",
  earlyWindow: "placement.replicaProactiveWindowSeconds",
  ram: "placement.contextsInRAM",
  saved: "placement.savedContextsMiB",
  protected: "placement.protected",
  policyMode: "placement.policy.mode",
  policyGpus: "placement.policy.gpus",
  split: "placement.splitMiB.",
} as const;

export const placementLabels: Record<string, MessageKey> = {
  [placement.single]: "modeleditor.field_single_gpu_memory_mib",
  [placement.replicas]: "modeleditor.field_simultaneous_copies",
  [placement.queue]: "modeleditor.field_waiting_requests_before_a_second_copy",
  [placement.replicaTTL]: "modeleditor.field_unload_the_copy_after_idle_seconds",
  [placement.savings]: "modeleditor.field_minimum_saving_seconds",
  [placement.early]: "modeleditor.field_early_copy_requests",
  [placement.earlyWindow]: "modeleditor.field_early_copy_window",
  [placement.ram]: "modeleditor.contexts_in_ram",
  [placement.saved]: "modeleditor.field_saved_contexts",
  [placement.protected]: "modeleditor.field_eviction_protection",
  [placement.policyMode]: "modeleditor.field_default_gpu_policy",
  [placement.policyGpus]: "modeleditor.field_policy_gpu_uuids_comma_separated",
};

export const placementChoices: Record<string, string[]> = {
  [placement.replicas]: ["0", "1", "2"],
  [placement.protected]: ["false", "true"],
  [placement.policyMode]: ["auto", "prefer", "force", "split"],
};

export function hasPlacement(values: Record<string, string>) {
  return Object.keys(values).some((key) => key.startsWith("placement."));
}

export function placementGpus(values: Record<string, string>) {
  return Object.keys(values)
    .filter((key) => key.startsWith(placement.split))
    .map((key) => key.slice(placement.split.length));
}

export function fieldLabel(key: string, gpus?: readonly { uuid: string }[]) {
  if (key.startsWith(placement.split)) return t("modeleditor.memory_on_gpu", { gpu: gpuName(key.slice(placement.split.length), gpus) });
  const label = labels[key] ?? placementLabels[key];
  return label ? t(label) : key;
}

export function fieldChoices(key: string, choices: Record<string, string[]>) {
  return choices[key] ?? placementChoices[key];
}

function mib(value: string) {
  if (value.trim() === "") return t("modeleditor.unset");
  const n = Number(value);
  return Number.isInteger(n) && n >= 0 ? `${n.toLocaleString(intlLocale() ?? "en-US")} MiB` : `${value} MiB`;
}

export function displayValue(key: string, value: string, gpus?: readonly { uuid: string }[]) {
  if (key === "unlisted") return value === "true" ? t("modeleditor.unlisted") : t("modeleditor.listed");
  if (key.startsWith("capabilities.")) return value === "true" ? t("modeleditor.yes") : t("modeleditor.no");
  if (key === sourceFields.repo || key === sourceFields.tags) return value || t("modeleditor.none");
  if (key === "ttl" && value === "-1") return t("modeleditor.global_timeout");
  if (key === "ttl" && value === "0") return t("modeleditor.never_unload");
  if (replicaFields.includes(key) && value === "auto") return t("modeleditor.automatic_2");
  if ((key === placement.early || key === placement.earlyWindow) && value === "0") return t("modeleditor.disabled");
  if (key === placement.single || key === placement.saved) return value === "0" ? t("modeleditor.disabled") : mib(value);
  if (key === placement.replicas) return { "0": t("modeleditor.default_one_copy"), "1": t("modeleditor.one_copy"), "2": t("modeleditor.up_to_two_copies") }[value] ?? value;
  if (key === placement.ram) return value === "true" ? t("modeleditor.yes") : t("modeleditor.no");
  if (key === placement.protected) return value === "true" ? t("modeleditor.protected") : t("modeleditor.not_protected");
  if (key === placement.policyMode) return { auto: t("modeleditor.policy_auto"), prefer: t("modeleditor.policy_prefer"), force: t("modeleditor.policy_force"), split: t("modeleditor.policy_split") }[value || "auto"] ?? value;
  if (key === placement.policyGpus) return value ? value.split(",").map((id) => gpuName(id.trim(), gpus)).join(", ") : t("modeleditor.none");
  if (key.startsWith(placement.split)) return value === "0" ? t("modeleditor.not_used") : mib(value);
  return value || (key === "projector" || key === "group" ? t("modeleditor.none") : t("modeleditor.default_2"));
}

export const replicaFields = [placement.queue, placement.replicaTTL, placement.savings, placement.early, placement.earlyWindow] as readonly string[];

// Opening early needs both values: zero in only one of them is not "off".
export function earlyCopyOn(draft: Record<string, string>) {
  return [placement.early, placement.earlyWindow].some((key) => key in draft && draft[key] !== "0");
}

export function changedFields(original: Record<string, string>, draft: Record<string, string>) {
  return Object.fromEntries(Object.entries(draft).filter(([key, value]) => value !== original[key] && (draft[placement.replicas] === "2" || !replicaFields.includes(key))));
}
