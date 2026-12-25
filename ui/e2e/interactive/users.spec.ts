import { expect, test, type Page } from "@playwright/test";
import { failing, fitsPhone, openAdmin, pick } from "./helpers/access";

// Users (#3484, #3485): who has access and why, giving and taking it, and
// asking whether somebody can use something.

const row = (page: Page, name: string) => page.getByRole("row").filter({ hasText: name });

test("an administrator finds who has no persona, and gives one after seeing what it adds", async ({ page }) => {
  await openAdmin(page, "users", "Users");
  await page.getByRole("button", { name: "Show them" }).click();
  await row(page, "Kevin Wilson").getByRole("link", { name: "Kevin Wilson" }).click();
  await page.getByRole("button", { name: "Add personas" }).click();
  await pick(page, /^Personas/, "inventory", /Inventory Analyst/, true);
  const sheet = page.getByRole("dialog", { name: "Add personas" });
  await expect(sheet.getByText(/They can use \d+ more tools/)).toBeVisible();
  await sheet.getByRole("button", { name: "Add", exact: true }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Inventory Analyst" })).toBeVisible();
});

test("access is stopped by keyboard, and only after the question", async ({ page }) => {
  await openAdmin(page, "users?q=park", "Users");
  await page.getByRole("button", { name: "Actions for David Park" }).press("Enter");
  await page.getByRole("menuitem", { name: "Set to No access…" }).press("Enter");
  const ask = page.getByRole("dialog", { name: "Set “David Park” to No access?" });
  await expect(ask).toContainText("their keys, the automations that they own or wrote");
  await expect(ask.getByRole("button", { name: "Set to No access" })).toBeEnabled();
  await expect(ask.getByRole("button", { name: "Keep access" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(ask).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Actions for David Park" })).toBeFocused();
  await expect(row(page, "David Park")).not.toContainText("No access");
});

test("“Can they use it, and why” is answered with the rule", async ({ page }) => {
  await openAdmin(page, "users/david.park%40example.com", "David Park");
  await page.getByRole("button", { name: "Find out if they can use something" }).click();
  await page.getByRole("searchbox").last().fill("trino_query");
  await expect(page.getByRole("listitem").filter({ hasText: "trino_query" }).first()).toContainText(/(Yes|No)[\s\S]*“(Finance Executive|Inventory Analyst)”/);
});

test("a change that is not saved does not look saved", async ({ page }) => {
  await failing(page, "POST", "/people/access");
  await openAdmin(page, "users/david.park%40example.com", "David Park");
  await page.getByRole("button", { name: "Add personas" }).click();
  await pick(page, /^Personas/, "store", /Store Manager/, true);
  const sheet = page.getByRole("dialog", { name: "Add personas" });
  await sheet.getByRole("button", { name: "Add", exact: true }).click();
  await expect(sheet.getByText(/Nothing was added: the database did not answer/)).toBeVisible();
  await expect(sheet.getByText("Store Manager").first()).toBeVisible();
});

test("the list and a user fit a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "users", "Users");
  await expect(page.getByRole("link", { name: "David Park" })).toBeVisible();
  await fitsPhone(page);
  await page.getByRole("link", { name: "David Park" }).click();
  await expect(page.getByRole("heading", { name: "David Park", level: 1 })).toBeVisible();
  await fitsPhone(page);
});
