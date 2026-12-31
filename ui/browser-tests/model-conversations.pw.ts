import { expect, test, type Page } from "@playwright/test";

async function mock(page: Page) {
  const state = {
    saves: true,
    deleted: [] as unknown[],
    saved: [
      { conversation: "00000000000000aa", client: "agent-one", tokens: 42000, bytes: 1153433600, savedAt: new Date().toISOString() },
      { conversation: "00000000000000bb", tokens: 11045, bytes: 285725840, savedAt: new Date().toISOString() },
    ],
  };
  // The event stream stays open, as the server keeps it: closing it clears the models.
  await page.addInitScript(() => {
    const fetch = window.fetch;
    window.fetch = (input, init) => {
      if (!String(input instanceof Request ? input.url : input).endsWith("/api/events")) return fetch(input, init);
      const models = ["saves", "plain"].map((id) => ({ id, name: "", description: "", state: "ready", unlisted: false, peerID: "" }));
      const event = JSON.stringify({ type: "modelStatus", data: JSON.stringify(models) });
      const body = new ReadableStream({ start: (stream) => stream.enqueue(new TextEncoder().encode(`data: ${event}\n\n`)) });
      return Promise.resolve(new Response(body, { headers: { "Content-Type": "text/event-stream" } }));
    };
  });
  await page.route("**/api/**", (route) => route.fulfill({ status: 404, body: "" }));
  await page.route("**/api/ui/session", (route) => route.fulfill({ status: 204 }));
  await page.route("**/api/placement", (route) => route.fulfill({ json: {
    models: [{ model: "saves", mode: "auto", gpus: [], splitGPUs: [], contextsInRAM: false, ...(state.saves ? { savesContexts: true } : {}) }, { model: "plain", mode: "auto", gpus: [], splitGPUs: [] }],
    gpus: [], instances: [], requests: [], moves: [],
  } }));
  await page.route("**/api/placement/contexts**", async (route) => {
    if (route.request().method() === "DELETE") {
      const body = route.request().postDataJSON();
      state.deleted.push(body);
      state.saved = body.all ? [] : state.saved.filter((item) => item.conversation !== body.conversation);
      return route.fulfill({ status: 204 });
    }
    return route.fulfill({ json: {
      model: "saves", limitBytes: 8589934592, usedBytes: state.saved.reduce((sum, item) => sum + item.bytes, 0), restores: 3, gainedMs: 125000,
      slots: [
        { instance: "saves", slot: 0, conversation: "00000000000000cc", client: "agent-one", tokens: 9000, busy: true },
        { instance: "saves", slot: 1, tokens: 0, busy: false },
      ],
      saved: state.saved,
    } });
  });
  return state;
}

test("conversations are listed and deleted for a model that saves them", async ({ page }) => {
  const state = await mock(page);
  await page.goto("/#/models/saves");
  await page.getByRole("tab", { name: "Conversations" }).click();

  const gpu = page.getByRole("table", { name: "On the GPU" });
  await expect(gpu.getByRole("row", { name: /00000000000000cc.*agent-one.*Answering/ })).toBeVisible();
  await expect(gpu.getByRole("row", { name: /Free/ })).toBeVisible();
  await expect(page.getByText("2m 5s")).toBeVisible();

  const disk = page.getByRole("table", { name: "On disk" });
  await expect(disk.getByRole("row", { name: /00000000000000aa.*42,000/ })).toBeVisible();
  await disk.getByRole("button", { name: "Delete conversation 00000000000000aa from disk" }).click();
  await expect(disk.getByText("00000000000000aa")).toHaveCount(0);
  await expect(disk.getByText("00000000000000bb")).toBeVisible();

  await page.getByRole("button", { name: "Delete all" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(state.deleted).toEqual([{ model: "saves", conversation: "00000000000000aa" }]);
  await page.getByRole("button", { name: "Delete all" }).click();
  await dialog.getByRole("button", { name: "Delete all" }).click();
  await expect(page.getByText("Nothing saved yet.", { exact: false })).toBeVisible();
  expect(state.deleted[1]).toEqual({ model: "saves", all: true });
});

test("the model page shows where contexts are saved and links to the switches", async ({ page }) => {
  await mock(page);
  await page.goto("/#/models/saves");
  await expect(page.getByText("RAM off")).toBeVisible();
  await expect(page.getByText("Disk on")).toBeVisible();
  await expect(page.getByRole("link", { name: "Change where contexts are saved" })).toHaveAttribute("href", "#/manager?edit=saves&at=contexts");
  await page.goto("/#/models/plain");
  await expect(page.getByRole("tab", { name: "Details" })).toBeVisible();
  await expect(page.getByText("Save contexts:")).toHaveCount(0);
});

test("the tab only exists while the model saves contexts", async ({ page }) => {
  const state = await mock(page);
  const placement = page.waitForResponse("**/api/placement");
  await page.goto("/#/models/plain");
  await placement;
  await expect(page.getByRole("tab", { name: "Details" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Conversations" })).toHaveCount(0);

  await page.goto("/#/models/saves");
  await expect(page.getByRole("tab", { name: "Conversations" })).toBeVisible();
  state.saves = false;
  await page.reload();
  await expect(page.getByRole("tab", { name: "Details" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Conversations" })).toHaveCount(0);
});

test("an answer asked for before deleting does not bring the conversation back", async ({ page }) => {
  await mock(page);
  await page.goto("/#/models/saves");
  await page.getByRole("tab", { name: "Conversations" }).click();
  const row = page.getByText("00000000000000aa");
  await expect(row).toBeVisible();

  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  let reached = () => {};
  const polling = new Promise<void>((resolve) => (reached = resolve));
  await page.route("**/api/placement/contexts**", async (route) => {
    reached();
    await held;
    await route.fulfill({ json: {
      model: "saves", limitBytes: 1, usedBytes: 1, restores: 0, gainedMs: 0, slots: [],
      saved: [{ conversation: "00000000000000aa", tokens: 1, bytes: 1, savedAt: new Date().toISOString() }],
    } });
  }, { times: 1 });
  await polling;
  await page.getByRole("button", { name: "Delete conversation 00000000000000aa from disk" }).click();
  await expect(row).toHaveCount(0);
  const late = page.waitForResponse("**/api/placement/contexts**");
  release();
  await (await late).finished();
  await page.waitForTimeout(200);
  await expect(row).toHaveCount(0);
});
