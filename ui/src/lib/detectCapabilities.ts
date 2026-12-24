import { apiFetch } from "./uiAuth";

// Names match the fields the model manager saves (capabilities.<name>).
export const capabilityNames = ["tools", "reasoning", "vision", "audio", "embeddings", "reranker"] as const;
export type CapabilityName = (typeof capabilityNames)[number];
export type Detected = Partial<Record<CapabilityName, boolean>>;

type Picture = { url: string; left: string; right: string };
type Options = {
  signal?: AbortSignal;
  onStep?: (step: CapabilityName) => void;
  picture?: () => Picture | undefined;
};

// A reasoning model may think for a while before it calls a tool.
const ANSWER_TOKENS = 2048;
// Refusals that say nothing about the model: no access, busy or not loaded.
const inconclusive = new Set([401, 403, 404, 408, 409, 429, 502, 503, 504]);

type Reply = { ok: true; data: any } | { ok: false; message: string };

async function post(path: string, body: object, signal?: AbortSignal): Promise<Reply> {
  const response = await apiFetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  const text = await response.text();
  let data: any;
  try { data = JSON.parse(text); } catch { data = undefined; }
  if (response.ok) return { ok: true, data };
  const message = data?.error?.message ?? (typeof data?.error === "string" ? data.error : text.slice(0, 200)) ?? "";
  if (inconclusive.has(response.status)) throw new Error(`${response.status}: ${message}`);
  return { ok: false, message };
}

/** Two random colours side by side, so a model that cannot see has to guess. */
export function drawPicture(): Picture | undefined {
  const colours = ["red", "green", "blue", "yellow", "black", "white"];
  const left = colours.splice(Math.floor(Math.random() * colours.length), 1)[0];
  const right = colours[Math.floor(Math.random() * colours.length)];
  const canvas = document.createElement("canvas");
  canvas.width = 256;
  canvas.height = 128;
  const context = canvas.getContext("2d");
  if (!context) return undefined;
  context.fillStyle = left;
  context.fillRect(0, 0, 128, 128);
  context.fillStyle = right;
  context.fillRect(128, 0, 128, 128);
  return { url: canvas.toDataURL("image/png"), left, right };
}

/** One second of a 440 Hz tone as base64 WAV (16 kHz, 16-bit, mono). */
export function toneWav(): string {
  const rate = 16_000;
  const view = new DataView(new ArrayBuffer(44 + rate * 2));
  const text = (at: number, s: string) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  text(0, "RIFF");
  view.setUint32(4, 36 + rate * 2, true);
  text(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  text(36, "data");
  view.setUint32(40, rate * 2, true);
  for (let i = 0; i < rate; i++) view.setInt16(44 + i * 2, Math.sin((2 * Math.PI * 440 * i) / rate) * 12_000, true);
  let binary = "";
  for (const byte of new Uint8Array(view.buffer)) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function thought(message: any): boolean {
  return !!(message?.reasoning_content || message?.reasoning) || /^\s*<think>/.test(message?.content ?? "");
}

function calledTool(message: any): boolean {
  return (message?.tool_calls ?? []).some((call: any) => {
    if (call?.function?.name !== "get_weather") return false;
    try { return /lisbo/i.test(JSON.parse(call.function.arguments).city); } catch { return false; }
  });
}

/**
 * Finds out what a model can do by asking it: every answer is checked, not
 * just accepted. Requests go one at a time through the normal API, so the
 * model is loaded if it is not already. Throws when the model cannot be asked.
 */
export async function detectCapabilities(model: string, options: Options = {}): Promise<Detected> {
  const { signal, onStep, picture = drawPicture } = options;
  const chat = (content: unknown, extra: object = {}) =>
    post("/v1/chat/completions", {
      model,
      messages: [{ role: "user", content }],
      max_tokens: ANSWER_TOKENS,
      temperature: 0,
      stream: false,
      ...extra,
    }, signal);
  const answer = (reply: Reply) => (reply.ok ? reply.data?.choices?.[0]?.message : undefined);

  onStep?.("reasoning");
  const plain = await chat("How many letters does the name of the capital of Portugal have? Answer with the number and the name.", {
    chat_template_kwargs: { enable_thinking: true },
  });
  // Some servers let an embedding model chat, and it writes nonsense.
  if (!/lisbo/i.test(answer(plain)?.content ?? "")) {
    onStep?.("reranker");
    const documents = ["Bread is baked in an oven.", "Lisbon is the capital of Portugal."];
    const ranked = await post("/v1/rerank", { model, query: "What is the capital of Portugal?", documents }, signal);
    const results: any[] = (ranked.ok && ranked.data?.results) || [];
    const score = (index: number) => results.find((r) => r?.index === index)?.relevance_score;
    if (score(1) > score(0)) return { tools: false, reasoning: false, vision: false, audio: false, embeddings: false, reranker: true };

    onStep?.("embeddings");
    const embedded = await post("/v1/embeddings", { model, input: "Lisbon" }, signal);
    if (embedded.ok && embedded.data?.data?.[0]?.embedding?.length > 1) {
      return { tools: false, reasoning: false, vision: false, audio: false, embeddings: true, reranker: false };
    }
    throw new Error(plain.ok ? "The model did not answer a simple question." : plain.message);
  }
  const found: Detected = { reasoning: thought(answer(plain)) };

  onStep?.("tools");
  const tools = await chat("What is the weather in Lisbon right now? Use the tool.", {
    tools: [{
      type: "function",
      function: {
        name: "get_weather",
        description: "Current weather in a city",
        parameters: { type: "object", properties: { city: { type: "string" } }, required: ["city"] },
      },
    }],
  });
  found.tools = calledTool(answer(tools));

  const image = picture();
  if (image) {
    onStep?.("vision");
    const seen = await chat([
      { type: "text", text: "The picture has two halves. Answer only with the colour of the left half and then the colour of the right half, in English." },
      { type: "image_url", image_url: { url: image.url } },
    ]);
    const words = String(answer(seen)?.content ?? "").toLowerCase();
    const left = words.lastIndexOf(image.left);
    found.vision = left >= 0 && words.lastIndexOf(image.right) > left;
  }

  // A tone has no answer to check. A server that ignores the audio reads the
  // same prompt with and without it, so the prompt has to grow.
  onStep?.("audio");
  const question = { type: "text", text: "Describe the sound." };
  const short = { max_tokens: 1 };
  const heard = await chat([question, { type: "input_audio", input_audio: { data: toneWav(), format: "wav" } }], short);
  const heardTokens = heard.ok ? heard.data?.usage?.prompt_tokens : undefined;
  if (heardTokens) {
    const silent = await chat([question], short);
    found.audio = silent.ok && heardTokens > silent.data?.usage?.prompt_tokens;
  } else {
    found.audio = false;
  }
  return found;
}
