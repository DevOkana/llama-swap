import { afterEach, expect, it } from "vitest";
import { setLocale } from "./index.svelte.js";
import { stateLabel } from "./states";

afterEach(() => setLocale("en"));

it("translates known states and shows unknown ones as received", () => {
  expect(stateLabel("ready")).toBe("ready");
  setLocale("es");
  expect(stateLabel("ready")).toBe("listo");
  expect(stateLabel("primary")).toBe("principal");
  expect(stateLabel("some-new-state")).toBe("some-new-state");
  expect(stateLabel("constructor")).toBe("constructor");
});
