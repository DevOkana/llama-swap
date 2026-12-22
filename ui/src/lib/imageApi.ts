import { t } from "$lib/i18n/index.svelte.js";
import type { ImageGenerationRequest, ImageGenerationResponse } from "./types";
import { playgroundRequestHeaders } from "./playgroundSession";
import { apiFetch } from "./uiAuth";

export async function generateImage(
  model: string,
  prompt: string,
  size: string,
  signal?: AbortSignal
): Promise<ImageGenerationResponse> {
  const request: ImageGenerationRequest = {
    model,
    prompt,
    n: 1,
    size,
  };

  const response = await apiFetch("/v1/images/generations", {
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
    throw new Error(t("imageapi.image_api_error", { status: response.status, error: errorText }));
  }

  return response.json();
}
