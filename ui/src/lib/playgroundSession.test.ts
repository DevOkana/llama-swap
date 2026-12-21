import { describe, expect, it, vi } from "vitest";
import { playgroundRequestHeaders, playgroundSessionHeaders, playgroundSessionID } from "./playgroundSession";

describe("playground session", () => {
  it("creates one five-character Playground session id", () => {
    expect(playgroundSessionID).toMatch(/^lspg-[a-z0-9]{5}$/);
    expect(playgroundSessionHeaders["X-Session-ID"]).toBe(playgroundSessionID);
  });

  it("keeps non-chat inference headers free of chat-only GPU overrides", () => {
    expect(playgroundRequestHeaders()).toEqual({ "X-Session-ID": playgroundSessionID });
    expect(playgroundRequestHeaders("force:GPU-123")).toEqual({ "X-Session-ID": playgroundSessionID, "X-Llama-Swap-GPU": "force:GPU-123" });
  });

  it("replaces a rejected random byte instead of retrying it forever", async () => {
    const bytes = [255, 252, 0, 1, 2, 3, 4];
    const spy = vi.spyOn(crypto, "getRandomValues").mockImplementation(<T extends ArrayBufferView | null>(array: T): T => {
      (array as unknown as Uint8Array)[0] = bytes.shift() ?? 0;
      return array;
    });
    try {
      vi.resetModules();
      const { playgroundSessionID: id } = await import("./playgroundSession");
      expect(id).toBe("lspg-abcde");
    } finally {
      spy.mockRestore();
    }
  });
});
