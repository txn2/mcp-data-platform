import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Storage (#3448): whether something is getting full, and what takes the room.

async function open(page: Page) {
  await authenticate(page);
  await page.goto("/portal/admin/storage");
  await expect(page.getByRole("heading", { name: "Storage", level: 1 })).toBeVisible();
}

test("the answer stands on top, and leads to what takes the room", async ({ page }) => {
  await open(page);
  await expect(page.getByRole("heading", { name: /^The database will reach its limit between/ })).toBeVisible();
  await page.getByRole("button", { name: "See what takes the room" }).press("Enter");
  await expect(page.getByRole("region", { name: "What takes the room in the database" })).toBeFocused();
  await expect(page.getByText("audit_logs", { exact: true })).toBeInViewport();
});

test("a place shows how it grew in 90 days, by keyboard", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "History of Bucket acme-portal-assets" }).press("Enter");
  await expect(page.getByRole("heading", { name: "How it grew" })).toBeVisible();
  await page.getByRole("radio", { name: "30 days" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("radio", { name: "90 days" })).toBeChecked();
});

test("an entry whose file is gone is found and opened", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page);
  const number = page.getByRole("button", { name: "2: Entries without their file, show them" });
  await number.click();
  await page.keyboard.press("Escape");
  await expect(number).toBeFocused();
  await number.click();
  await page.getByRole("link", { name: "Returns by region" }).click();
  await expect(page).toHaveURL(/\/admin\/assets\/asset-1$/);
});

test("the limit is changed in the settings", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "Change the limit" }).click();
  await expect(page).toHaveURL(/\/admin\/settings\/storage$/);
});
