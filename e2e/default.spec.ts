import { test, expect } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("http://dozzle:8080/");
});

test("has right title", async ({ page }) => {
  await expect(page).toHaveTitle(/.* - Dozzle/);
});

test("has dashboard text", async ({ page }) => {
  await expect(page.getByRole("columnheader", { name: "Name" })).toBeVisible();
});

test("the usage switch has names", async ({ page }) => {
  await expect(page.getByRole("button", { name: "Usage over time" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Current usage" })).toBeVisible();
});

test("click on settings button", async ({ page }) => {
  await page.getByTestId("settings").click();
  await expect(page).toHaveURL(/\/settings\/general$/);
  await expect(page.getByRole("heading", { name: "Appearance" })).toBeVisible();
});

test("shortcut for fuzzy search", async ({ page }) => {
  await page.locator("body").press("Control+k");
  await expect(page.locator(".modal").getByPlaceholder("Search apps…")).toBeVisible();
});

test.describe("es locale", () => {
  test.use({ locale: "es" });

  test("translated text", async ({ page }) => {
    await expect(page.getByTestId("search")).toContainText("Buscar");
  });
});
