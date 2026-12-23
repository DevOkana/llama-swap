import { t } from "$lib/i18n/index.svelte.js";

// Translate only messages owned by the manager; filenames and unknown server
// details stay verbatim, as do log lines and reason codes.
export function taskTitle(title: string): string {
  if (title === "Find exact duplicate model files") return t("tasktext.find_duplicates");
  if (title === "Delete selected storage leftovers") return t("tasktext.delete_leftovers");
  if (title === "model manager settings") return t("tasktext.manager_settings");
  if (title.startsWith("routing: ")) return t("tasktext.routing", { mode: title.slice(9) });
  if (title.startsWith("Merge registrations into ")) return t("tasktext.merge", { model: title.slice(25) });
  return title;
}

function idleReason(reason: string): string {
  if (reason === "previous server still shutting down") return t("tasktext.previous_server");
  if (reason === "server not ready") return t("tasktext.server_not_ready");
  if (reason.startsWith("models are loaded: ")) return t("tasktext.models_loaded", { models: reason.slice(19) });
  const requests = /^(\d+) requests in flight$/.exec(reason);
  return requests ? t("tasktext.requests_inflight", { count: requests[1] }) : reason;
}

export function taskMessage(message: string): string {
  if (message === "applying configuration and waiting for reload") return t("tasktext.applying");
  if (message === "Server does not support Range; restarting this file from zero") return t("tasktext.range_warning");
  const idlePrefix = "waiting for the server to be idle; ";
  if (message.startsWith(idlePrefix)) return t("tasktext.waiting_idle", { reason: idleReason(message.slice(idlePrefix.length)) });
  const taskPrefix = "waiting for configuration task: ";
  if (message.startsWith(taskPrefix)) return t("tasktext.waiting_config", { task: taskTitle(message.slice(taskPrefix.length)) });
  const bytes = /^Checking existing copy: (.*) \((\d+) bytes scanned\)$/.exec(message);
  if (bytes) return t("tasktext.checking_copy_bytes", { file: bytes[1], count: bytes[2] });
  const prefix = "Checking existing copy: ";
  if (message.startsWith(prefix)) return t("tasktext.checking_copy", { file: message.slice(prefix.length) });
  return message;
}
