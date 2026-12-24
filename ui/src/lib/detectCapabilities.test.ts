import { afterEach, describe, expect, it, vi } from "vitest";
import { detectCapabilities, toneWav } from "./detectCapabilities";

const picture = () => ({ url: "data:image/png;base64,AA==", left: "red", right: "blue" });

type Answer = { status?: number; body: unknown };
function serve(answer: (path: string, body: any) => Answer) {
  const paths: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    paths.push(path);
    const { status = 200, body } = answer(path, JSON.parse(String(init.body)));
    return new Response(JSON.stringify(body), { status });
  }));
  return paths;
}
const say = (message: object, prompt_tokens = 10) => ({ body: { choices: [{ message }], usage: { prompt_tokens } } });
const refuse = (status: number, message = "not supported") => ({ status, body: { error: { message } } });
const kind = (body: any) => (body.tools ? "tools" : Array.isArray(body.messages[0].content) ? body.messages[0].content.at(-1).type : "text");

afterEach(() => vi.unstubAllGlobals());

describe("detectCapabilities", () => {
  it("checks every answer of a model that can do everything", async () => {
    serve((_, body) => {
      switch (kind(body)) {
        case "tools": return say({ tool_calls: [{ function: { name: "get_weather", arguments: '{"city":"Lisbon"}' } }] });
        case "image_url": return say({ content: "Red and blue." });
        case "input_audio": return say({ content: "A" }, 60);
        case "text": return say({ content: "6, Lisbon", reasoning_content: "Counting" });
      }
      return refuse(400);
    });
    const steps: string[] = [];
    expect(await detectCapabilities("m", { picture, onStep: (s) => steps.push(s) })).toEqual({
      tools: true, reasoning: true, vision: true, audio: true,
    });
    expect(steps).toEqual(["reasoning", "tools", "vision", "audio"]);
  });

  it("does not believe answers that ignore the tool, the picture or the sound", async () => {
    serve((_, body) => {
      switch (kind(body)) {
        case "tools": return say({ content: "It is sunny in Lisbon." });
        case "image_url": return say({ content: "Blue and red." });
        default: return say({ content: "6, Lisbon" });
      }
    });
    expect(await detectCapabilities("m", { picture })).toEqual({
      tools: false, reasoning: false, vision: false, audio: false,
    });
  });

  it("treats refused inputs as missing abilities", async () => {
    serve((_, body) => (kind(body) === "text" ? say({ content: "<think>hm</think>6, Lisbon" }) : refuse(500)));
    expect(await detectCapabilities("m", { picture })).toMatchObject({ reasoning: true, tools: false, vision: false, audio: false });
  });

  it("recognises an embeddings model, even if its server lets it chat", async () => {
    serve((path) => {
      if (path.endsWith("/embeddings")) return { body: { data: [{ embedding: [0.1, 0.2] }] } };
      return path.endsWith("/completions") ? say({ content: "ofofof" }) : refuse(501);
    });
    expect(await detectCapabilities("m", { picture })).toMatchObject({ embeddings: true, reranker: false, tools: false });
  });

  it("recognises a reranker by the order it gives", async () => {
    const paths = serve((path) => path.endsWith("/rerank")
      ? { body: { results: [{ index: 1, relevance_score: 0.9 }, { index: 0, relevance_score: 0.1 }] } }
      : refuse(501));
    expect(await detectCapabilities("m", { picture })).toMatchObject({ embeddings: false, reranker: true });
    expect(paths).not.toContain("/v1/embeddings");
  });

  it("reports a model that cannot be asked instead of clearing its abilities", async () => {
    serve(() => refuse(503, "loading failed"));
    await expect(detectCapabilities("m", { picture })).rejects.toThrow("loading failed");
    serve(() => refuse(500, "broken"));
    await expect(detectCapabilities("m", { picture })).rejects.toThrow("broken");
  });
});

it("builds a valid WAV header", () => {
  const wav = atob(toneWav());
  expect(wav.slice(0, 4) + wav.slice(8, 16) + wav.slice(36, 40)).toBe("RIFFWAVEfmt data");
  expect(wav.length).toBe(44 + 32_000);
});
