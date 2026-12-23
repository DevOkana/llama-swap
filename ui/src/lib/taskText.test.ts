import { afterEach, expect, it } from "vitest";
import { setLocale } from "$lib/i18n/index.svelte.js";
import { taskMessage, taskTitle } from "./taskText";
import { formatSpeed, formatTokenCount } from "./format";

afterEach(() => setLocale("en"));

it("localizes manager status text but preserves model names and unknown details", () => {
  setLocale("es");
  expect(taskTitle("Merge registrations into model-name")).toBe("Unir registros en model-name");
  expect(taskMessage("waiting for the server to be idle; models are loaded: model-name")).toBe("esperando a que el servidor quede inactivo; hay modelos cargados: model-name");
  expect(taskMessage("Checking existing copy: model.gguf (1024 bytes scanned)")).toBe("Comprobando copia existente: model.gguf (1024 bytes revisados)");
  expect(taskMessage("model.gguf")).toBe("model.gguf");
  expect(formatSpeed(-1)).toBe("desconocido");
  expect(formatTokenCount(-1)).toBe("desconocido");
});
