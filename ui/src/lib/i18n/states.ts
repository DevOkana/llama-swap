import { t } from "./index.svelte.js";
import type { MessageKey } from "./messages";

const states: Record<string, MessageKey> = {
  ready: "modelload.state_ready",
  starting: "modelload.state_starting",
  stopping: "modelload.state_stopping",
  stopped: "modelload.state_stopped",
  unknown: "modelload.state_unknown",
  queued: "modelload.state_queued",
  loading: "manualplacementpanel.loading_state",
  connected: "connectionstatus.connected",
  connecting: "connectionstatus.connecting",
  disconnected: "connectionstatus.disconnected",
  primary: "state.primary",
  replica: "state.replica",
  saturated: "state.saturated",
  draining: "state.draining",
  pending: "state.pending",
  active: "state.active",
  running: "state.running",
  done: "state.done",
  failed: "state.failed",
  cancelled: "state.cancelled",
  paused: "state.paused",
  interrupted: "state.interrupted",
};

/** Text for a state or role reported by the server; unknown values are shown as received. */
export function stateLabel(state: string): string {
  return Object.hasOwn(states, state) ? t(states[state]) : state;
}
