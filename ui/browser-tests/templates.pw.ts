import { expect, test } from "@playwright/test";

test("templates are grouped, ordered and fit a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 });
  await page.addInitScript(() => {
    sessionStorage.setItem("/api/manager/key", "browser-test-key");
    localStorage.setItem("ui-locale", "es");
  });
  const template = { cmd: "llama-server " + "x".repeat(150), group: "large", ttl: 600, defaultCtx: 4096, maxCtx: 8192, kvTypes: ["q8_0"] };
  await page.route("**/api/manager/settings", (route) => route.fulfill({ json: {
    configSha: "cfg", settings: { dirs: [], vramGiB: 16, ramGiB: 32, freeMarginPercent: 5, allowedFlags: [], templates: { zzz: template, aaa: template } }, groups: ["large"], mounts: [],
  } }));
  await page.route("**/api/manager/routing?*", (route) => route.fulfill({ json: { configSha: "cfg", use: "group", pools: null, proposedPools: { vram: 16384, ram: 0 }, models: [], groups: {}, globalTTL: 600 } }));
  await page.route("**/api/manager/storage", (route) => route.fulfill({ json: { devices: [] } }));
  await page.route("**/api/manager/storage/leftovers", (route) => route.fulfill({ json: { items: [] } }));
  await page.route("**/api/manager/backups", (route) => route.fulfill({ json: { backups: [] } }));
  await page.goto("/browser-tests/settings-placement.html#/settings?section=advanced");
  const advanced = page.getByRole("region", { name: "Ajustes avanzados del gestor de modelos" });
  await expect(advanced).toBeVisible();
  const summaries = advanced.locator("summary");
  await expect(summaries.nth(0)).toContainText("aaa");
  await expect(summaries.nth(1)).toContainText("zzz");
  await summaries.first().click();
  await expect(advanced.getByText("Identificación y comando").first()).toBeVisible();
  await expect(advanced.getByText("Valores del modelo").first()).toBeVisible();
  await expect(advanced.getByText("Contexto y caché").first()).toBeVisible();
  expect(await advanced.evaluate((node) => node.scrollWidth <= node.clientWidth)).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
