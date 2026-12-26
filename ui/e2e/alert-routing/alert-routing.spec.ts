import { expect, test, type Page } from "@playwright/test";

// #2909: where an administrator sets who an alert tells, and where they read
// what was delivered. test/acceptance/issue_2909_test.go runs each case and
// checks its effect through the platform.
//
// ROUTING_BASE_URL is the portal's origin, ROUTING_API_KEY an administrator's
// key, ROUTING_PERSON the address added to API changes, and ROUTING_CHANNEL a
// channel with at least one delivery.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2909_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("ROUTING_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the API catalogs page opens API changes in Settings", async ({ page }) => {
  await page.goto("/portal/admin/api-catalogs");
  await page.getByRole("main").getByRole("button", { name: /^More/ }).first().click();
  await page.getByRole("menuitem", { name: "Alert recipients for API changes" }).click();
  await expect(page).toHaveURL(/\/portal\/admin\/settings\/api-changes$/);
  await expect(page.getByRole("heading", { level: 2, name: "Recipients", exact: true })).toBeVisible();
});

test("a person is added to API changes in Settings", async ({ page }) => {
  await page.goto("/portal/admin/settings/api-changes");
  await page.getByRole("group", { name: "Recipients" }).getByRole("combobox", { name: "Recipients" }).click();
  await page.keyboard.type(env("ROUTING_PERSON"));
  await page.getByRole("option").filter({ hasText: env("ROUTING_PERSON") }).first().click();
  await page.keyboard.press("Escape");
  const saved = page.waitForResponse(
    (r) => r.url().endsWith("/api/v1/admin/settings/api-changes") && r.request().method() === "PUT" && r.ok(),
  );
  await page.getByRole("button", { name: "Save" }).click();
  await saved;
});

test("a channel's Delivery history opens filtered to it", async ({ page }) => {
  const channel = env("ROUTING_CHANNEL");
  await page.goto("/portal/admin/settings/channels");
  await page.getByRole("button", { name: `More actions for ${channel}` }).click();
  await page.getByRole("menuitem", { name: "Delivery history" }).click();
  await expect(page).toHaveURL(/\/portal\/admin\/audit\/delivery\?f\.ch=/);
  await expect(page.getByRole("tab", { name: "Delivery history" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("button", { name: new RegExp(`Channel.*${channel}`) }).first()).toBeVisible();
  const rows = page.getByRole("row").filter({ hasText: channel });
  await expect(rows.first()).toBeVisible();
});
