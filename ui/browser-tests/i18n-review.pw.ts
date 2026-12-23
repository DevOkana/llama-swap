import { expect, test } from "@playwright/test";

test("log controls change language without translating server output", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("ui-locale", "es"));
  await page.goto("/browser-tests/log-panel.html");
  await expect(page.getByTitle("Cambiar tamaño de letra")).toBeVisible();
  await page.getByTitle("Alternar filtro").click();
  await expect(page.getByPlaceholder("Filtrar registros (regex)...")).toBeVisible();
  await expect(page.locator("pre")).toHaveText("server started\nmodel loaded");
  await page.evaluate(() => (window as unknown as { setTestLocale: (locale: string) => void }).setTestLocale("en"));
  await expect(page.getByTitle("Change font size")).toBeVisible();
  await expect(page.locator("pre")).toHaveText("server started\nmodel loaded");
});

test("activity graph labels use the selected Spanish locale", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("ui-locale", "es"));
  await page.goto("/browser-tests/activity-graphs.html");
  await expect(page.getByRole("heading", { name: "Uso de tokens", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Volumen de peticiones" })).toBeVisible();
});

test("manager task controls use the selected Spanish locale", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("ui-locale", "es"));
  await page.goto("/browser-tests/tasks.html");
  await expect(page.getByRole("button", { name: "Pausar" })).toBeVisible();
  await expect(page.locator("main")).toContainText("En ejecución");
  await expect(page.getByText("org/model")).toBeVisible();
});
