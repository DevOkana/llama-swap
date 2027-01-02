import { expect, test, type Page } from "@playwright/test";

const sections = ["general", "memory", "models", "router", "storage", "backups", "startup", "advanced"] as const;
type Section = typeof sections[number];
const link = (page: Page, section: Section) => page.locator(`#settings-${section}`);
const save = (page: Page) => page.getByRole("button", { name: "Save", exact: true });

async function open(page: Page, section: Section) {
  await link(page, section).click();
  await expect(link(page, section)).toHaveAttribute("aria-current", "page");
  await expect(page).toHaveURL("/#/settings" + (section === "general" ? "" : "?section=" + section));
}

async function confirmSave(page: Page) {
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await save(page).click();
  await page.getByRole("dialog").getByRole("button", { name: "Confirm save" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(save(page)).toHaveCount(0);
}

async function mockSettings(page: Page, signedIn = true, longLists = false) {
  if (signedIn) await page.addInitScript(() => sessionStorage.setItem("/api/manager/key", "test-key"));
  const models = Array.from({ length: 22 }, (_, i) => ({
    id: "model-" + String(i + 1).padStart(2, "0"), group: "local", ttl: 60, estimated: false,
    current: { vram: 1024 }, vramMiB: 1024, ramMiB: 0, cpuMiB: 0, ctx: 8192, kvType: "q8_0",
  }));
  const items = models.map(({ id }, index) => ({
    identity: id, path: `/models/${id}.gguf`, size: 1024, kind: index >= (longLists ? 11 : 1) ? "partial_download" : "unused_model",
  }));
  const template = { cmd: "llama-server", group: "local", ttl: 600, defaultCtx: 4096, maxCtx: 8192, kvTypes: ["q8_0"] };
  let settings = {
    vramGiB: 16, ramGiB: 32, freeMarginPercent: 5, downloadLimitMBps: 0, allowedFlags: ["--temp"],
    dirs: [{ id: "local", label: "Local", path: "/models", kind: "gguf" }],
    templates: { standard: template, ...Object.fromEntries(models.map(({ id }) => [id, template])) },
  };
  let startupOptions = { extraListen: ["192.0.2.1:9000"], watchConfig: false };
  const group = { swap: true, exclusive: false, persistent: false, loadTogether: false, members: [] };
  const groups = longLists ? Object.fromEntries(models.map(({ id }) => [id, group])) : {};
  const backups = longLists ? models.map(({ id }, index) => ({
    id, name: id + ".yaml", size: 1024, modifiedAt: "2026-03-01T10:00:00Z", latest: index === 0,
  })) : [];
  const requests = { storage: 0, leftovers: 0, scans: 0, settings: 0, routing: 0, saves: [] as unknown[], deletes: [] as unknown[] };
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const configSha = "sha-" + requests.saves.length;
    if (path === "/api/ui/session" || path === "/api/events") return route.fulfill({ status: 204 });
    if (path === "/api/performance") return route.fulfill({ json: { enabled: false } });
    if (request.method() === "POST" && path.startsWith("/api/manager/")) {
      const body = request.postDataJSON();
      if (path === "/api/manager/storage/duplicates") requests.scans++;
      else if (path === "/api/manager/storage/delete") requests.deletes.push(body);
      else {
        requests.saves.push(body);
        if (body.settings) settings = body.settings;
        if (body.startup) startupOptions = body.startup;
        for (const model of models) {
          model.ttl = body.ttls?.[model.id] ?? model.ttl;
          model.current = body.models?.[model.id] ?? model.current;
        }
      }
      return route.fulfill({ json: { state: "done", id: "save", kind: path.split("/").pop() } });
    }
    if (path === "/api/manager/settings") {
      requests.settings++;
      return route.fulfill({ json: {
        configSha, settings, groups: ["local"], mounts: [], startupOptions,
        startup: { config: "/etc/config.yaml", configDir: "", listen: ":8080", tlsCertFile: "", tlsKeyFile: "", listenTailcat: "", watchConfig: false },
        extraListeners: startupOptions.extraListen.map((address) => address.startsWith("192.0.2.")
          ? { address, open: false, error: "cannot assign requested address" } : { address, open: true }),
      } });
    }
    if (path === "/api/manager/routing") {
      requests.routing++;
      return route.fulfill({ json: {
        configSha, models, use: "capacity", pools: { vram: 16384 }, proposedPools: { vram: 16384, ram: 0 }, globalTTL: 600,
        groups: { ...groups, local: { ...group, members: models.map((m) => m.id) } },
      } });
    }
    if (path === "/api/manager/storage") {
      requests.storage++;
      return route.fulfill({ json: { devices: [] } });
    }
    if (path === "/api/manager/storage/leftovers") {
      requests.leftovers++;
      return route.fulfill({ json: { items } });
    }
    if (path === "/api/manager/backups") return route.fulfill({ json: { backups } });
    return route.fulfill({ status: 404 });
  });
  return requests;
}

test("Settings links support keyboard navigation, history, reload and unknown sections", async ({ page }) => {
  await mockSettings(page);
  await page.goto("/#/settings");
  await expect(page.getByRole("heading", { name: "Appearance" })).toBeVisible();
  await link(page, "models").focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL("/#/settings?section=models");
  await expect(page.getByRole("heading", { name: "Settings", level: 2 })).toHaveText("Settings");
  await expect(page.locator('a[data-sidebar="menu-button"][href="#/settings"]')).toHaveAttribute("data-active", "true");
  await expect(page.getByRole("heading", { name: "Appearance" })).toHaveCount(0);
  await open(page, "storage");
  await page.goBack();
  await expect(link(page, "models")).toHaveAttribute("aria-current", "page");
  await page.goForward();
  await page.reload();
  await expect(link(page, "storage")).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("searchbox", { name: /Search files/ })).toBeVisible();
  await page.goto("/#/settings?section=unknown");
  await expect(link(page, "general")).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "Appearance" })).toBeVisible();
});

test("unsaved edits survive navigation and filtered saves keep the full drafts", async ({ page }) => {
  const requests = await mockSettings(page);
  await page.setViewportSize({ width: 375, height: 640 });
  await page.goto("/#/settings?section=memory");
  const download = page.getByRole("spinbutton", { name: /Download limit/ });
  await download.fill("15");
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  expect(requests.settings).toBe(1);
  await open(page, "models");
  await expect.poll(() => requests.settings).toBe(2);
  const idle = page.getByRole("spinbutton", { name: "Idle unload seconds for model-01" });
  await idle.fill("-1");
  await expect(link(page, "models")).toHaveAccessibleName(/Unsaved changes.*Error/);
  await expect(link(page, "models").locator("svg")).toBeVisible();
  await expect(save(page)).toBeDisabled();
  await idle.fill("90");
  await page.getByRole("textbox", { name: "New group name" }).fill("pending");
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await open(page, "router");
  await expect(link(page, "models")).toHaveAccessibleName(/Unsaved changes/);
  const vram = page.getByRole("spinbutton", { name: "VRAM MiB for model-01" });
  await vram.fill("2048");
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await open(page, "general");
  for (const section of ["memory", "models", "router"] as const) {
    await expect(link(page, section)).toHaveAccessibleName(/Unsaved changes/);
  }
  await page.goBack();
  await expect(vram).toHaveValue("2048");
  expect(requests.settings).toBe(2);
  const search = page.getByRole("searchbox", { name: /Search models/ });
  await search.fill("MODEL-22");
  await expect(page.locator('[aria-labelledby^="settings-"] tbody tr')).toHaveCount(1);
  await expect(vram).toHaveCount(0);
  await confirmSave(page);
  const capacities = Object.fromEntries(Array.from({ length: 22 }, (_, i) =>
    ["model-" + String(i + 1).padStart(2, "0"), { vram: i ? 1024 : 2048 }]));
  expect(requests.saves[0]).toEqual({ configSha: "sha-0", use: "capacity", pools: { vram: 16384 }, models: capacities });

  await open(page, "models");
  await expect(idle).toHaveValue("90");
  await expect(page.getByRole("textbox", { name: "New group name" })).toHaveValue("pending");
  await search.fill("model-22");
  await expect(page.locator('[aria-labelledby^="settings-"] tbody tr')).toHaveCount(1);
  await confirmSave(page);
  expect(requests.saves[1]).toEqual({ configSha: "sha-1", ttls: { "model-01": 90 } });
  await open(page, "memory");
  await expect(download).toHaveValue("15");
  await open(page, "advanced");
  await page.locator('[aria-labelledby="settings-advanced"] summary').first().click();
  await page.getByRole("spinbutton", { name: /TTL \(seconds\)/ }).fill("180");
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await open(page, "memory");
  await expect(link(page, "advanced")).toHaveAccessibleName(/Unsaved changes/);
  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await open(page, "advanced");
  await confirmSave(page);
  expect(requests.saves[2]).toMatchObject({
    configSha: "sha-2", settings: { downloadLimitMBps: 15, templates: { "model-01": { ttl: 180 }, standard: { ttl: 600 } } },
  });
  await expect(link(page, "memory")).toHaveAccessibleName("Memory and disks");
});

test("filtering storage restricts the count and deletion to visible files", async ({ page }) => {
  const requests = await mockSettings(page);
  await page.goto("/#/settings?section=storage");
  await page.getByRole("checkbox", { name: "Select unused model model-01.gguf" }).check();
  await page.getByRole("button", { name: "Select all leftovers" }).click();
  await expect(page.getByText(/22 selected · 22 files/)).toBeVisible();
  const search = page.getByRole("searchbox", { name: /Search files/ });
  await search.fill("missing");
  const remove = page.getByRole("button", { name: "Delete selected" });
  await expect(remove).toBeDisabled();
  await search.fill("MODEL-22");
  await expect(page.getByRole("checkbox")).toHaveCount(1);
  await expect(page.getByText(/1 selected · 1 file · 1 KiB/)).toBeVisible();
  await remove.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("1 item, 1 file");
  await dialog.getByRole("button", { name: "Delete files" }).click();
  await expect.poll(() => requests.deletes).toEqual([{ identities: ["model-22"] }]);
});

test("GPU polling stops when leaving Router", async ({ page }) => {
  await page.clock.install();
  const requests = await mockSettings(page);
  await page.goto("/#/settings?section=router");
  await expect(page.getByRole("searchbox")).toBeVisible();
  await expect.poll(() => requests.routing).toBe(2);
  await page.clock.fastForward(5100);
  await expect.poll(() => requests.routing).toBe(3);
  await open(page, "models");
  await page.clock.fastForward(12000);
  expect(requests.routing).toBe(3);
});

test("signed-out sections have one sign-in prompt and General stays usable", async ({ page }) => {
  const requests = await mockSettings(page, false);
  await page.goto("/#/settings");
  await page.locator("#incognito").click();
  await expect(page.locator("#incognito")).toHaveAttribute("aria-checked", "true");
  for (const section of sections.slice(1)) {
    await open(page, section);
    await expect(page.getByText(/Sign in with the manager key/)).toHaveCount(1);
    await expect(page.getByRole("button", { name: "Sign in" })).toHaveCount(1);
    await expect(page.locator('[aria-labelledby^="settings-"] table')).toHaveCount(0);
  }
  expect(requests.settings).toBe(0);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
});

test("disabled manager shows one explanation and keeps General available", async ({ page }) => {
  await mockSettings(page);
  await page.route("**/api/manager/settings", (route) => route.fulfill({ status: 403, json: {} }));
  await page.goto("/#/settings?section=models");
  await expect(page.getByRole("alert")).toHaveText(/Access denied/);
  await expect(page.getByRole("button", { name: "Sign in" })).toHaveCount(0);
  await open(page, "general");
  await expect(page.getByRole("heading", { name: "Appearance" })).toBeVisible();
});

test("long lists scroll inside each Settings section at 1280 × 800", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockSettings(page, true, true);
  await page.goto("/#/settings");
  const lists = { general: 0, memory: 0, models: 2, router: 1, storage: 2, backups: 1, startup: 0, advanced: 1 };
  for (const section of sections) {
    await open(page, section);
    if (section !== "general") await expect(page.getByRole("button", { name: "Lock" })).toBeVisible();
    const pane = page.locator(`[aria-labelledby="settings-${section}"]`);
    const regions = pane.locator('[role="region"][tabindex="0"]');
    await expect(regions).toHaveCount(lists[section]);
    for (const region of await regions.all()) {
      await expect(region).toHaveAccessibleName(/.+/);
      await expect.poll(() => region.evaluate((node) => node.scrollHeight > node.clientHeight)).toBe(true);
    }
    expect(await pane.evaluate((node) => Math.max(node.scrollHeight, document.documentElement.scrollHeight,
      ...Array.from(document.querySelectorAll("main"), (el) => el.scrollHeight))), section).toBeLessThanOrEqual(1200);
  }
});

test("focus refresh keeps edits and storage selections without repeating expensive scans", async ({ page }) => {
  await page.clock.install();
  const requests = await mockSettings(page);
  await page.goto("/#/settings?section=memory");
  const download = page.getByRole("spinbutton", { name: /Download limit/ });
  await download.fill("15");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => requests.settings).toBe(2);
  await expect(page.getByRole("button", { name: "Refresh", exact: true })).toBeEnabled();
  await page.clock.fastForward(31000);
  await expect.poll(() => requests.settings).toBe(3);
  await expect(download).toHaveValue("15");
  expect(requests.leftovers).toBe(0);
  await open(page, "storage");
  const checkbox = page.getByRole("checkbox", { name: "Select unused model model-01.gguf" });
  await checkbox.check();
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => requests.storage).toBe(2);
  await page.clock.fastForward(61000);
  await expect(checkbox).toBeChecked();
  expect(requests.leftovers).toBe(1);
  expect(requests.scans).toBe(0);
  await open(page, "memory");
  await expect(download).toHaveValue("15");
});

test("startup options are checked, saved on their own and keep the service address", async ({ page }) => {
  const requests = await mockSettings(page);
  await page.goto("/#/settings?section=memory");
  await page.getByRole("spinbutton", { name: /Download limit/ }).fill("15");
  await open(page, "startup");
  const pane = page.locator('[aria-labelledby="settings-startup"]');
  await expect(pane.getByText("always open")).toBeVisible();
  await expect(pane.getByText("Not open: cannot assign requested address")).toBeVisible();
  await expect(save(page)).toHaveCount(0);

  await pane.getByRole("button", { name: "Remove 192.0.2.1:9000" }).click();
  await pane.getByRole("button", { name: "Add address" }).click();
  const address = pane.getByRole("textbox", { name: "Extra address 1" });
  await address.fill("9000");
  await expect(save(page)).toBeDisabled();
  await expect(pane.getByRole("alert")).toContainText("host:port");
  await address.fill("127.0.0.1:9000");
  await pane.getByRole("switch", { name: /Reload when the configuration file changes/ }).click();
  await expect(link(page, "startup")).toHaveAccessibleName(/Unsaved changes/);
  await open(page, "general");
  await open(page, "startup");
  await expect(address).toHaveValue("127.0.0.1:9000");

  await expect(save(page)).toBeInViewport({ ratio: 1 });
  await save(page).click();
  await expect(save(page)).toHaveCount(0);
  expect(requests.saves).toEqual([{ configSha: "sha-0", startup: { extraListen: ["127.0.0.1:9000"], watchConfig: true } }]);
  await expect(pane.getByText("open", { exact: true })).toBeVisible();
  await open(page, "memory");
  await expect(page.getByRole("spinbutton", { name: /Download limit/ })).toHaveValue("15");
});

test("leaving or locking asks before dropping unsaved edits", async ({ page }) => {
  await mockSettings(page);
  await page.goto("/#/settings?section=memory");
  const limit = page.getByRole("spinbutton", { name: /Download limit/ });
  await limit.fill("15");
  const asked: string[] = [];
  let accept = false;
  page.on("dialog", (dialog) => { asked.push(dialog.type()); return accept ? dialog.accept() : dialog.dismiss(); });

  await page.getByRole("link", { name: "Logs" }).click();
  await expect.poll(() => asked.length).toBe(1);
  await expect(page).toHaveURL(/#\/settings\?section=memory$/);
  await page.evaluate(() => history.back());
  await expect.poll(() => asked.length).toBe(2);
  await expect(page).toHaveURL(/#\/settings\?section=memory$/);
  await page.getByRole("button", { name: "Lock" }).click();
  await expect.poll(() => asked.length).toBe(3);
  await expect(limit).toHaveValue("15");
  await open(page, "startup");
  await open(page, "memory");
  expect(asked).toEqual(["confirm", "confirm", "confirm"]);

  accept = true;
  await page.getByRole("link", { name: "Logs" }).click();
  await expect(page).toHaveURL(/#\/logs$/);
  await expect(limit).toHaveCount(0);
  await page.getByRole("link", { name: "Settings", exact: true }).click();
  await open(page, "memory");
  await page.getByRole("link", { name: "Logs" }).click();
  await expect(page).toHaveURL(/#\/logs$/);
  expect(asked).toHaveLength(4);
});

test("the model list follows the window height and stays clear of the help button", async ({ page }) => {
  await mockSettings(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/#/settings?section=models");
  const list = page.getByRole("region", { name: "Models", exact: true }).last();
  const gap = async () => {
    const box = await list.boundingBox();
    return page.viewportSize()!.height - box!.y - box!.height;
  };
  const height = async () => (await list.boundingBox())!.height;
  for (const size of [{ width: 1280, height: 900 }, { width: 1920, height: 1080 }, { width: 820, height: 1180 }]) {
    await page.setViewportSize(size);
    await expect.poll(gap).toBeGreaterThanOrEqual(78);
    await expect.poll(gap).toBeLessThanOrEqual(100);
  }
  await page.setViewportSize({ width: 1280, height: 500 });
  await expect.poll(height).toBeGreaterThanOrEqual(250);
});

test("scrollbars follow the light and dark modes", async ({ page }) => {
  await mockSettings(page);
  await page.goto("/#/settings?section=models");
  const style = () => page.getByRole("region", { name: "Models", exact: true }).last().evaluate((node) => {
    const { colorScheme, scrollbarColor, scrollbarWidth } = getComputedStyle(node);
    return { colorScheme, scrollbarColor, scrollbarWidth };
  });
  await page.emulateMedia({ colorScheme: "light" });
  await expect.poll(async () => (await style()).colorScheme).toBe("light");
  const light = await style();
  await page.emulateMedia({ colorScheme: "dark" });
  await expect.poll(async () => (await style()).colorScheme).toBe("dark");
  const dark = await style();
  expect(dark.scrollbarWidth).toBe("thin");
  expect(dark.scrollbarColor).not.toBe(light.scrollbarColor);
});

test("disk paths stay readable on a tablet", async ({ page }) => {
  await mockSettings(page);
  await page.setViewportSize({ width: 820, height: 1180 });
  await page.goto("/#/settings?section=memory");
  const path = page.getByRole("textbox", { name: "Directory path" }).first();
  await expect(path).toBeVisible();
  expect((await path.boundingBox())!.width).toBeGreaterThan(150);
});

for (const width of [375, 768, 1280, 1920]) {
  test(`all sections fit at ${width}px`, async ({ page }) => {
    await mockSettings(page);
    await page.setViewportSize({ width, height: 760 });
    await page.emulateMedia({ colorScheme: width === 375 || width === 1280 ? "dark" : "light" });
    await page.addInitScript(() => localStorage.setItem("ui-locale", "es"));
    await page.goto("/#/settings");
    const nav = page.getByRole("navigation", { name: "Ajustes" });
    await expect(nav).toHaveCSS("flex-direction", width < 1024 ? "row" : "column");
    for (const section of sections) {
      await open(page, section);
      if (section !== "general") await expect(page.getByRole("button", { name: "Bloquear" })).toBeVisible();
      if (section === "advanced") await page.locator('[aria-labelledby="settings-advanced"] summary').first().click();
      if (section === "storage") await expect(page.getByRole("searchbox")).toBeVisible();
      const pane = page.locator(`[aria-labelledby="settings-${section}"]`);
      await pane.evaluate((node) => { node.scrollTop = node.scrollHeight; });
      await expect(link(page, section)).toBeInViewport({ ratio: 0.99 });
      expect(await pane.evaluate((node) =>
        [document.documentElement, ...document.querySelectorAll("main"), node].every((el) => el.scrollWidth <= el.clientWidth)
      ), section).toBe(true);
    }
  });
}
