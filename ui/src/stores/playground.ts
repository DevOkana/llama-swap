import type { MessageKey } from "$lib/i18n/messages";
import { get } from "svelte/store";
import { persistentStore } from "./persistent";

export type PlaygroundTab = "chat" | "images" | "videos" | "speech" | "audio" | "realtime" | "rerank" | "embeddings" | "concurrency";

export const playgroundTabs: { id: PlaygroundTab; label: MessageKey }[] = [
  { id: "chat", label: "playground.chat" },
  { id: "images", label: "playground.images" },
  { id: "videos", label: "playground.videos" },
  { id: "speech", label: "playground.speech" },
  { id: "audio", label: "playground.transcription" },
  { id: "realtime", label: "playground.realtime" },
  { id: "rerank", label: "playground.rerank" },
  { id: "embeddings", label: "playground.embeddings" },
  { id: "concurrency", label: "playground.load_test" },
];

export const selectedPlaygroundTab = persistentStore<PlaygroundTab>("playground-selected-tab", "chat");

/**
 * Drop a stored tab that no longer exists.
 *
 * "docs" was a tab here until Help became its own page. A browser that last
 * left the Playground on it would select a tab with nothing behind it: every
 * panel hidden, and a header reading "Playground /".
 */
export function resetUnknownPlaygroundTab(): void {
  if (!playgroundTabs.some((tab) => tab.id === get(selectedPlaygroundTab))) {
    selectedPlaygroundTab.set(playgroundTabs[0].id);
  }
}

resetUnknownPlaygroundTab();
