import { test, expect } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("http://dozzle:8080/");
});

test.describe("default", () => {
  test("homepage", async ({ page, isMobile }) => {
    if (isMobile) {
      await page.getByTestId("browse").click();
    }
    await expect(page.getByTestId("navigation")).toHaveScreenshot();
  });
});

test.describe("dark", () => {
  test.use({ colorScheme: "dark" });
  test("homepage", async ({ page, isMobile }) => {
    if (isMobile) {
      await page.getByTestId("browse").click();
    }
    await expect(page.getByTestId("navigation")).toHaveScreenshot();
  });
});

test.describe("rtl", () => {
  test.use({ locale: "ar" });
  test("settings", async ({ page }) => {
    // The unseen-release badge follows live GitHub releases, so pin it to none.
    await page.route("**/api/releases", (route) => route.fulfill({ json: [] }));
    await page.goto("http://dozzle:8080/settings");
    await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
    await expect(page).toHaveScreenshot();
  });
});
