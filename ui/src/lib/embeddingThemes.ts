import { t } from "$lib/i18n/index.svelte.js";
import { embeddings, type EmbeddingEntry } from "./embeddingsApi";
import { THEME_PHRASES } from "./embeddingSpecies";

export interface EmbeddingArtwork {
  vector: number[];
  comparison?: number[];
  themes: number[][];
}

const cache = new Map<string, Promise<number[][]>>();

function readThemes(data: EmbeddingEntry[], offset = 0): number[][] {
  const byIndex = new Map(data.map(({ index, embedding }) => [index, embedding]));
  const themes = THEME_PHRASES.map((_, i) => byIndex.get(i + offset));
  if (data.length !== themes.length + offset || byIndex.size !== data.length || !themes.every(Array.isArray)) {
    throw new Error(t("embeddingthemes.the_model_did_not_embed_every_theme"));
  }
  return themes;
}

/** The model's embeddings of THEME_PHRASES, requested once per model and page load. */
export function themeEmbeddings(model: string, responseModel?: string): Promise<number[][]> {
  const key = JSON.stringify([model, responseModel]);
  let themes = cache.get(key);
  if (!themes) {
    // Shared between callers, so one of them going away must not abort it.
    themes = embeddings(model, THEME_PHRASES, new AbortController().signal).then((response) => {
      if (responseModel && response.model && response.model !== responseModel) {
        throw new Error(t("embeddingthemes.the_text_and_themes_were_embedded_by_different_models"));
      }
      return readThemes(response.data ?? []);
    });
    themes.catch(() => cache.delete(key));
    cache.set(key, themes);
  }
  return themes;
}

/** Embed the texts and themes together so they share one routing decision. */
export async function embedRoutedArtwork(
  model: string,
  input: string,
  comparison: string,
  signal: AbortSignal,
): Promise<EmbeddingArtwork> {
  const inputs = comparison ? [input, comparison] : [input];
  const { data } = await embeddings(model, [...inputs, ...THEME_PHRASES], signal);
  const vector = data?.find(({ index }) => index === 0)?.embedding;
  const otherVector = comparison ? data?.find(({ index }) => index === 1)?.embedding : undefined;
  if (!Array.isArray(vector) || (comparison && !Array.isArray(otherVector))) {
    throw new Error(t("embeddingthemes.the_response_contained_an_invalid_embedding_vector"));
  }
  return { vector, comparison: otherVector, themes: readThemes(data, inputs.length) };
}
