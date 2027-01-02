import { expect, test, type Locator, type Page } from "@playwright/test";

const number = (i: number) => String(i + 1).padStart(2, "0");
const registered = Array.from({ length: 30 }, (_, i) => "model-" + number(i));
const file = (name: string, model?: string) => ({
  dir: "a", path: "/models/" + name + ".gguf", size: 1024, parts: 1, missing: 0,
  registered: model ? [model] : null, mmproj: name.startsWith("mmproj"),
});

async function mockManager(page: Page) {
  const files = [
    ...Array.from({ length: 40 }, (_, i) => file("local-" + number(i), registered[i])),
    ...Array.from({ length: 10 }, (_, i) => file("mmproj-" + number(i))),
  ];
  const state = {
    registered: [...registered], files, reads: [] as string[],
    posts: [] as { path: string; body: unknown }[],
  };
  await page.addInitScript(() => sessionStorage.setItem("/api/manager/key", "test-key"));
  await page.route("**/api/**", (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname.replace("/api/manager/", "");
    if (path === "/api/ui/session" || path === "/api/events") return route.fulfill({ status: 204 });
    if (path === "/api/performance") return route.fulfill({ json: { enabled: false } });
    if (request.method() === "POST") {
      const body = request.postDataJSON();
      state.posts.push({ path, body });
      if (path === "local/delete") {
        state.files = state.files.filter((row) => row.path !== body.path);
        return route.fulfill({ json: { files: 1, bytes: 1024 } });
      }
      if (path === "local/move") return route.fulfill({ json: { id: "moving", title: "Move", kind: "move", state: "done" } });
      if (path === "register/inspect") return route.fulfill({ json: { projectors: [], contextLength: 8192 } });
      if (path === "profile") return route.fulfill({ json: { capabilities: [], source: {} } });
      if (path === "register/context" || path === "register/preview") {
        return route.fulfill({ json: { ctx: 8192, ctxPerSlot: 8192, sequences: 1, diff: "+model", configSha: "cfg", planSha: "plan" } });
      }
      return route.fulfill({ status: 400 });
    }
    state.reads.push(path);
    if (path === "status") return route.fulfill({ json: {
      registered: state.registered, vramGiB: 24, ramGiB: 64, running: [], freeMarginPercent: 5,
      dirs: ["a", "b"].map((id) => ({
        id, label: id === "a" ? "Models" : "Archive", path: id === "a" ? "/models" : "/archive",
        freeBytes: 8000000, totalBytes: 10000000,
      })),
      templates: [{ name: "standard", group: "local", defaultCtx: 8192, maxCtx: 32768, kvTypes: ["q8_0"] }],
    } });
    if (path === "local") return route.fulfill({ json: state.files });
    if (path === "tasks") return route.fulfill({ json: registered.map((id) => ({ id, title: id, kind: "download", state: "done" })) });
    if (path === "orphans" || path === "merge/suggestions") return route.fulfill({ json: [] });
    if (path === "search") return route.fulfill({ json: registered.map((id) => ({ id: "org/" + id, downloads: 10, likes: 1 })) });
    if (path === "repo") return route.fulfill({ json: {
      repo: "org/model-01", sha: "rev", quants: registered.map((id) => ({ name: id, files: [id], size: 1024 })),
    } });
    return route.fulfill({ status: 404 });
  });
  await page.goto("/#/manager");
  await expect(page.getByRole("tab", { name: "Local (50)" })).toBeVisible();
  return state;
}

const tab = (page: Page, name: string) => page.getByRole("tab", { name, exact: true });
const region = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const focusWindow = (page: Page) => page.evaluate(() => { window.dispatchEvent(new Event("focus")); });

async function checkList(page: Page, list: Locator) {
  await expect(list).toBeVisible();
  expect(await page.locator("main main").evaluate((pane) =>
    Math.max(document.documentElement.scrollHeight, pane.scrollHeight)
  )).toBeLessThanOrEqual(1200);
  await expect(list).toHaveAttribute("tabindex", "0");
  expect(await list.evaluate((node) => node.scrollHeight > node.clientHeight)).toBe(true);
  await list.focus();
  await page.keyboard.press("End");
  await expect.poll(() => list.evaluate((node) => node.scrollHeight - node.clientHeight - node.scrollTop)).toBeLessThanOrEqual(1);
}

test.use({ viewport: { width: 1280, height: 800 } });

test("Local filters both sets and groups projectors with move and delete actions", async ({ page }) => {
  const state = await mockManager(page);
  await tab(page, "Local (50)").click();
  await expect(page.getByRole("button", { name: "Not registered (10)" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Registered (30)", exact: true }).click();
  await checkList(page, region(page, "Registered"));
  const search = page.getByRole("searchbox", { name: /Search files/ });
  await search.fill("MODEL-14");
  await expect(region(page, "Registered").getByRole("link")).toHaveCount(1);
  await expect(region(page, "Registered").getByText("local-14")).toBeVisible();
  await search.fill("local-38");
  await page.getByRole("button", { name: "Not registered (1)" }).click();
  await expect(region(page, "Not registered").getByRole("button", { name: "Register", exact: true })).toHaveCount(1);
  await search.clear();
  const projectors = page.locator("details").filter({ hasText: "Vision projectors (10)" });
  await expect(projectors).toHaveJSProperty("open", false);
  await projectors.locator("summary").click();
  await expect(projectors.getByText("Vision projectors are chosen when registering a model")).toHaveCount(1);
  await expect(projectors.getByRole("button", { name: "Register", exact: true })).toHaveCount(0);
  await checkList(page, region(page, "Vision projectors"));
  await projectors.getByRole("button", { name: "Actions for mmproj-01" }).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.getByRole("dialog")).toContainText("This cannot be undone.");
  await page.getByRole("button", { name: "Delete permanently" }).click();
  await expect(page.getByText("Vision projectors (9)", { exact: true })).toBeVisible();
  expect(state.posts).toContainEqual({ path: "local/delete", body: { dir: "a", path: "/models/mmproj-01.gguf" } });
  await page.getByRole("button", { name: "Actions for mmproj-02" }).click();
  await page.getByRole("menuitem", { name: "Move to Archive" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Move", exact: true }).click();
  await expect(tab(page, "Tasks")).toHaveAttribute("aria-selected", "true");
  expect(state.posts).toContainEqual({ path: "local/move", body: { dir: "a", path: "/models/mmproj-02.gguf", to: "b" } });
});

test("registered refresh keeps checked models, the filter and scroll position", async ({ page }) => {
  const state = await mockManager(page);
  await tab(page, "Registered").click();
  const list = region(page, "Models");
  const search = page.getByRole("searchbox", { name: "Filter registered models" });
  await search.fill("model-");
  await expect(list.getByRole("heading", { name: "Chat (30)" })).toHaveCSS("position", "sticky");
  const checked = list.getByRole("checkbox", { name: "Select model-01 to merge" });
  await checked.check();
  await checkList(page, list);
  await expect(page.locator("main main").getByRole("button", { name: "Refresh", exact: true })).toBeEnabled();
  const top = await list.evaluate((node) => node.scrollTop = 175);
  state.registered.push("model-31");
  await focusWindow(page);
  await expect(list.getByRole("checkbox")).toHaveCount(31);
  await expect(checked).toBeChecked();
  await expect(search).toHaveValue("model-");
  expect(await list.evaluate((node) => node.scrollTop)).toBe(top);
  await search.fill("model-31");
  await expect(list.getByRole("link")).toHaveCount(1);
  expect(await list.evaluate((node) => node.scrollHeight)).toBeLessThan(160);
});

test("a registration stays open and keeps edits across automatic refresh", async ({ page }) => {
  const state = await mockManager(page);
  await tab(page, "Local (50)").click();
  await region(page, "Not registered").getByRole("button", { name: "Register", exact: true }).first().click();
  const dialog = page.getByRole("dialog");
  const name = dialog.getByRole("textbox", { name: "Model name", exact: true });
  await name.fill("custom-name");
  await expect(dialog.getByRole("button", { name: "Validate and preview" })).toBeEnabled();
  const count = state.reads.filter((path) => path === "local").length;
  await focusWindow(page);
  await expect.poll(() => state.reads.filter((path) => path === "local").length).toBeGreaterThan(count);
  await expect(name).toHaveValue("custom-name");
  await dialog.getByRole("button", { name: "Validate and preview" }).click();
  await expect(dialog).toContainText("Review registration");
  expect(state.posts.find((post) => post.path === "register/preview")?.body).toMatchObject({ name: "custom-name", file: "local-31.gguf" });
});

test("tasks, search results and quantizations scroll inside their cards", async ({ page }) => {
  await mockManager(page);
  await tab(page, "Tasks").click();
  await checkList(page, region(page, "Task history"));
  await tab(page, "Hugging Face").click();
  await page.getByLabel("Search Hugging Face").fill("model");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await checkList(page, region(page, "Search results"));
  await region(page, "Search results").getByRole("button", { name: /org\/model-01/ }).click();
  await checkList(page, region(page, "Quantizations"));
});

for (const width of [375, 768, 1280, 1920]) {
  test(`manager tabs fit at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await mockManager(page);
    for (const name of ["Local (50)", "Registered", "Tasks", "Hugging Face"]) {
      await tab(page, name).click();
      await expect(tab(page, name)).toHaveAttribute("aria-selected", "true");
      expect(await page.evaluate(() => [document.documentElement, ...document.querySelectorAll("main")]
        .every((node) => node.scrollWidth <= node.clientWidth)), name).toBe(true);
    }
  });
}
