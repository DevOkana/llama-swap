import { expect, test } from "@playwright/test";

test("configuration backups show dates, protect the newest and confirm selected names", async ({ page }) => {
  const newest = { id: "new", name: "config.yaml.bak-manager-20261220-120000-2", size: 2048, modifiedAt: "2026-12-20T12:00:00Z", latest: true };
  const older = { id: "old", name: "config.yaml.bak-manager-20261219-120000-1", size: 1024, modifiedAt: "2026-12-19T12:00:00Z", latest: false };
  let backups = [newest, older];
  let deleted: unknown;
  await page.addInitScript(() => sessionStorage.setItem("/api/manager/key", "browser-test-key"));
  await page.route("**/api/manager/settings", (route) => route.fulfill({ json: {
    configSha: "config-1", settings: { dirs: [], vramGiB: 16, ramGiB: 32, freeMarginPercent: 5, downloadLimitMBps: 0, allowedFlags: [], templates: {} }, groups: [], mounts: [],
  } }));
  await page.route("**/api/manager/routing?*", (route) => route.fulfill({ json: {
    configSha: "config-1", use: "group", pools: null, proposedPools: { vram: 16384, ram: 0 }, models: [], groups: {}, globalTTL: 600,
  } }));
  await page.route("**/api/manager/storage", (route) => route.fulfill({ json: { devices: [] } }));
  await page.route("**/api/manager/storage/leftovers", (route) => route.fulfill({ json: { items: [] } }));
  await page.route("**/api/manager/backups", async (route) => {
    if (route.request().method() === "POST") {
      deleted = route.request().postDataJSON();
      backups = [newest];
      await route.fulfill({ json: { deleted: 1 } });
    } else await route.fulfill({ json: { backups } });
  });
  await page.goto("/browser-tests/settings-placement.html#/settings?section=backups");
  const panel = page.getByRole("region", { name: "Configuration backups" });
  await expect(panel.getByText(older.name)).toBeVisible();
  await expect(panel.getByText(/1 KiB/)).toBeVisible();
  await expect(panel.getByRole("checkbox", { name: `Select ${newest.name}` })).toBeDisabled();
  await panel.getByRole("checkbox", { name: `Select ${older.name}` }).check();
  await panel.getByRole("button", { name: "Delete selected backups" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(older.name)).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(deleted).toBeUndefined();
  await panel.getByRole("button", { name: "Delete selected backups" }).click();
  await dialog.getByRole("button", { name: "Delete backups" }).click();
  await expect.poll(() => deleted).toEqual({ ids: ["old"] });
  await expect(panel.getByText(older.name)).toHaveCount(0);
  await expect(panel.getByText(newest.name)).toBeVisible();
});
