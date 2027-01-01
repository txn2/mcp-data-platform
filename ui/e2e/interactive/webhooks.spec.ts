import { expect, test } from "@playwright/test";
import { failing, fitsPhone, openAdmin } from "./helpers/access";

// Webhooks (#3490 to #3497): what comes in, what was refused, and where it is set.

test("a source that refuses everything leads to what was refused and what to do", async ({ page }) => {
  await openAdmin(page, "webhooks", "Webhooks");
  await page.getByRole("button", { name: "Show", exact: true }).click();
  await page.getByRole("button", { name: /^Show all \d+$/ }).first().click();
  await page.getByRole("button", { name: "View the rejected requests of stock-counts" }).click();
  await expect(page.getByRole("tab", { name: "Rejected" })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("main").getByRole("table").getByRole("link").first().click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page.getByRole("dialog").getByText("Solution:")).toBeVisible();
});

test("the numbers of the last seven days are one press away", async ({ page }) => {
  await openAdmin(page, "webhooks?tab=requests", "Webhooks");
  await page.getByRole("button", { name: /^(7 days|Last 7 days)/ }).click();
  await expect(page).toHaveURL(/at=7d/);
  await expect(page.getByRole("heading", { name: "Received events" })).toBeVisible();
});

test("a source is turned off after a question, and on again with Undo", async ({ page }) => {
  await openAdmin(page, "webhooks/supplier-prices", "supplier-prices");
  await page.getByRole("button", { name: "More actions" }).press("Enter");
  await page.getByRole("menuitem", { name: /^Turn off/ }).press("Enter");
  await page.getByRole("dialog").getByRole("button", { name: "Turn off" }).press("Enter");
  await expect(page.getByText("supplier-prices was turned off")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).press("Enter");
  await expect(page.getByText("This source is turned off.")).toHaveCount(0);
});

test("a change that was not saved keeps what was typed", async ({ page }) => {
  await failing(page, "PUT", "/webhooks/sources/");
  await openAdmin(page, "webhooks/email-events/edit", "email-events");
  // The navigation has one of that name too, and it is there first.
  await page.getByRole("main").getByRole("button", { name: "Settings", exact: true }).click();
  const most = page.getByLabel(/^Rate limit/);
  await most.fill("4321");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText(/the database did not answer/).first()).toBeVisible();
  await expect(most).toHaveValue(/^4,?321$/);
});

test("the list, a mailbox and a new source fit a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "webhooks", "Webhooks");
  await fitsPhone(page);
  await page.goto("/portal/admin/webhooks/invoice-inbox");
  await expect(page.getByRole("heading", { name: "invoice-inbox", level: 1 })).toBeVisible();
  await fitsPhone(page);
  await page.goto("/portal/admin/webhooks/new");
  await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
  await fitsPhone(page);
});
