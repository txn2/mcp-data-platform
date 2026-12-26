import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// An application database (#3467 to #3469), against the mock portal's
// "acme-shop", which is in trouble.

async function open(page: Page, part: string) {
  await authenticate(page);
  await page.goto(`/portal/admin/connections/appdb/acme-shop/${part}`);
}

test("health says what needs attention, and ends a session only after a question", async ({ page }) => {
  await open(page, "health");
  await expect(page.getByRole("heading", { name: /^The database is in trouble: \d+ things need attention$/ })).toBeVisible();
  await page.getByRole("button", { name: "End the session…" }).first().click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a waiting migration is tried and taken back", async ({ page }) => {
  await open(page, "migrations?schema=shop");
  await page.getByRole("button", { name: "Try them now…" }).click();
  await expect(page.getByRole("dialog")).toContainText("the tables they change can be locked");
  await page.getByRole("dialog").getByRole("button", { name: /^Try (it|them)$/ }).click();
  await expect(page.getByText("Everything was taken back, so the database is as before.")).toBeVisible();
});

test("the console reads only until somebody allows more, and asks before it changes data", async ({ page }) => {
  await open(page, "console");
  const readOnly = page.getByRole("switch", { name: /^Read only/ });
  await expect(readOnly).toBeChecked();
  await page.getByRole("textbox", { name: /^SQL/ }).fill("SELECT * FROM stores LIMIT 3");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByRole("region", { name: "Rows of result 1" }).getByRole("row")).toHaveCount(4);
  await readOnly.click();
  await page.getByRole("textbox", { name: /^SQL/ }).fill("DROP TABLE coupons");
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(page.getByRole("dialog")).toContainText("There is no undo.");
  await page.getByRole("dialog").getByRole("button", { name: "Run it" }).click();
  await expect(readOnly).toBeChecked();
});

test("what was typed stays while the other parts are open, and is gone after a reload", async ({ page }) => {
  await open(page, "console");
  await page.getByRole("textbox", { name: /^SQL/ }).fill("SELECT 1");
  await page.getByRole("tab", { name: /^Health/ }).click();
  await page.getByRole("tab", { name: /^Console/ }).click();
  await expect(page.getByRole("textbox", { name: /^SQL/ })).toHaveValue("SELECT 1");
  await page.reload();
  await expect(page.getByRole("textbox", { name: /^SQL/ })).toHaveValue("");
});
