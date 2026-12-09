import { test, expect } from "@playwright/test";

// Not dozzle:8080, for the same reason as mobile-shell.spec.ts. Every page load there adds
// lines to that container's own log, and agent.spec and remote-host.spec need that log's
// startup line on screen.
const BASE = "http://logs-viewer:8080";

test("route by name", async ({ page }) => {
  await page.goto(`${BASE}/show?name=dozzle_e2e_logspam`);
  await expect(page).toHaveURL(/\/container/);
});

test("route by names skips unknown names", async ({ page }) => {
  await page.goto(`${BASE}/show?name=dozzle_e2e_logspam,does-not-exist`);
  await expect(page).toHaveURL(/\/container/);
});

test("route by name and hostname", async ({ page }) => {
  await page.goto(`${BASE}/show?name=dozzle_e2e_logspam&hostname=logs`);
  await expect(page).toHaveURL(/\/container/);
});

test("route by name skips hosts with another hostname", async ({ page }) => {
  await page.goto(`${BASE}/show?name=dozzle_e2e_logspam&hostname=does-not-exist`);
  await expect(page).toHaveURL(`${BASE}/`);
});
