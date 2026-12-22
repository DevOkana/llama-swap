import { t } from "$lib/i18n/index.svelte.js";
import type { SpeechGenerationRequest } from "./types";
import { playgroundRequestHeaders } from "./playgroundSession";
import { apiFetch } from "./uiAuth";

export async function generateSpeech(
  model: string,
  input: string,
  voice: string,
  signal?: AbortSignal
): Promise<Blob> {
  const request: SpeechGenerationRequest = {
    model,
    input,
    voice,
  };

  const response = await apiFetch("/v1/audio/speech", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      ...playgroundRequestHeaders(),
    },
    body: JSON.stringify(request),
    signal,
  });

  if (!response.ok) {
    const errorText = await response.text();
    throw new Error(t("speechapi.speech_api_error", { status: response.status, error: errorText }));
  }

  return response.blob();
}
