import { describe, it, expect } from "vitest";
import { messages } from "./messages";

const keys = Object.keys(messages) as (keyof typeof messages)[];

describe("i18n messages", () => {
  it("each key has non-empty en and es", () => {
    for (const key of keys) {
      expect(messages[key].en).not.toBe("");
      expect(messages[key].es).not.toBe("");
    }
  });

  it("each key has ordered params", () => {
    for (const key of keys) {
      const en = messages[key].en;
      const es = messages[key].es;
      const enParams = en.match(/{(\w+)}/g) || [];
      const esParams = es.match(/{(\w+)}/g) || [];
      expect(enParams).toEqual(esParams);
    }
  });
});
