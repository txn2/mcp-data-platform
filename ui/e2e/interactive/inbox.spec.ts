import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The Inbox (#3306 to #3309), as the person it is addressed to uses it: what
// waits is answered where it stands, and nothing typed is lost.

const PHONE = { width: 390, height: 844 };
const main = (page: Page) => page.getByRole("main");
const row = (page: Page, title: string) => main(page).getByRole("listitem").filter({ has: page.getByRole("heading", { name: title }) }).first();

async function open(page: Page, at = "") {
  await authenticate(page);
  await page.goto(`/portal/feedback${at}`);
  await expect(page.getByRole("heading", { name: "Inbox", level: 1 })).toBeVisible();
}

test("what an approval does is read before it is approved, all in the row", async ({ page }) => {
  await open(page);
  const approval = row(page, "Put release 41 of “marketing” on production");
  await expect(approval.getByRole("button", { name: "Approve" })).toHaveCount(0);
  await approval.getByRole("button", { name: "See what it does" }).click();
  await expect(approval.getByText(/An approval cannot be undone/)).toBeVisible();
  await approval.getByRole("button", { name: "Approve" }).click();
  await expect(approval.getByRole("status")).toBeVisible();
  await expect(page).toHaveURL(/\/feedback$/);
});

test("access is given at once and taken back, by keyboard", async ({ page }) => {
  await open(page);
  const asked = row(page, "Q4 Revenue Dashboard");
  await expect(asked).toContainText("Priya Patel");
  await asked.getByRole("button", { name: "Let them change it" }).press("Enter");
  await expect(asked.getByRole("status")).toContainText("Priya Patel can change it now, and was told.");
  await asked.getByRole("button", { name: "Undo" }).press("Enter");
  await expect(asked.getByRole("button", { name: "Let them change it" })).toBeVisible();
});

test("an answer is not thrown away without asking", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: /^Mentions/ }).click();
  const mention = main(page).getByRole("list", { name: "Waiting for you" }).getByRole("listitem").first();
  await mention.getByRole("button", { name: "Answer", exact: true }).click();
  const box = mention.getByRole("textbox");
  await expect(box).toBeFocused();
  await box.fill("Yes, on the day it is bought.");
  await box.press("Escape");
  await expect(page.getByRole("alertdialog").or(page.getByRole("dialog"))).toBeVisible();
});

test("a conversation opens beside the list, and Back closes it", async ({ page }) => {
  await open(page, "#recent");
  await page.getByRole("searchbox", { name: "Search text, people or items" }).fill("Regional");
  await expect(page).toHaveURL(/q=Regional#recent$/);
  await main(page).getByRole("link", { name: /Q3 Regional Review/ }).first().click();
  const panel = page.getByRole("dialog");
  await expect(panel.getByRole("link", { name: "Open the asset" })).toBeVisible();
  await page.goBack();
  await expect(panel).toHaveCount(0);
  await expect(page.getByRole("searchbox", { name: "Search text, people or items" })).toHaveValue("Regional");
});

test("a question for everyone is posted, and one like it is offered first", async ({ page }) => {
  await open(page, "#general");
  await page.getByRole("button", { name: "New post" }).click();
  const sheet = page.getByRole("dialog", { name: "New post" });
  await sheet.getByRole("textbox", { name: "Your message" }).fill("Which numbers do we use for a holiday week?");
  await expect(sheet.getByText("Someone may have written this already")).toBeVisible();
  await sheet.getByRole("button", { name: "Post", exact: true }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByRole("dialog").getByText("Which numbers do we use for a holiday week?")).toBeVisible();
});

test("notifications are read, marked and marked back", async ({ page }) => {
  await open(page, "#notifications");
  await page.getByRole("button", { name: /^Not read/ }).click();
  await expect(page).toHaveURL(/f\.unread=yes#notifications$/);
  const first = main(page).getByRole("listitem").first();
  await first.getByRole("button", { name: "Mark as read" }).click();
  await expect(first.getByRole("button", { name: "Mark as not read" })).toBeVisible();
  await page.getByRole("button", { name: /^Mark all \d+ as read$/ }).click();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: /^Mark all \d+ as read$/ })).toBeVisible();
  await expect(page.getByText("Kept for 90 days.")).toBeVisible();
});

for (const tab of ["waiting", "recent", "general", "notifications"]) {
  test(`${tab} fits a phone, and only the page scrolls`, async ({ page }) => {
    await page.setViewportSize(PHONE);
    await open(page, `#${tab}`);
    await expect(main(page).getByRole("listitem").first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    const scrolls = await main(page).evaluate((el) => [...el.querySelectorAll("*")].filter((n) => ["auto", "scroll"].includes(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight + 1).length);
    expect(scrolls).toBe(0);
  });
}
