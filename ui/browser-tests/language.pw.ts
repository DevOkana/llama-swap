import { test, expect } from "@playwright/test";

test("header language selector updates the interface and settings", async ({ page }) => {
  await page.route("**/api/ui/session", (route) => route.fulfill({ status: 204 }));
  await page.goto("/#/settings");
  const language = page.locator("header select");
  await language.selectOption("es");
  await expect(page.locator("html")).toHaveAttribute("lang", "es");
  await expect(language).toHaveAttribute("aria-label", "Idioma");
  await expect(page.getByText("Idioma", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.locator("header select")).toHaveValue("es");
  await page.locator("header select").selectOption("en");
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
});
