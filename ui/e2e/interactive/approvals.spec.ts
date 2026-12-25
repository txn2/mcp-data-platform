import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Approvals (#3331, #3332) in the assembled portal: what waits for the reader,
// one request with what a yes does, and the way on to the next one.

async function open(page: Page, path: string): Promise<void> {
  await authenticate(page);
  await page.goto(`/portal${path}`);
}

test("a release is allowed and not carried out, and the page says who does it", async ({ page }) => {
  await open(page, "/approvals");
  await page.getByRole("link", { name: /Put release 41/ }).first().click();
  await expect(page).toHaveURL(/\/portal\/approvals\/apr_release_store$/);
  await expect(page.getByText(/This does not start automatically/)).toBeVisible();
  await page.getByRole("button", { name: "Approve…" }).first().click();
  await page.getByRole("dialog").getByRole("button", { name: "Approve", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Approved" })).toBeFocused();
  await expect(page.getByText(/It is not done yet\./)).toBeVisible();
  await page.getByRole("button", { name: /^Next one:/ }).click();
  await expect(page).not.toHaveURL(/apr_release_store/);
});

test("declining keeps what was typed until it is sent, and shows it afterwards", async ({ page }) => {
  await open(page, "/approvals/apr_public_benefits");
  await page.getByRole("button", { name: "Decline…" }).first().click();
  const sheet = page.getByRole("dialog");
  await sheet.getByRole("textbox").fill("Not before the new prices are in.");
  await sheet.getByRole("button", { name: "Decline", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Declined" })).toBeVisible();
  await expect(page.getByText("Not before the new prices are in.").first()).toBeVisible();
});

test("the address of an old email opens the request", async ({ page }) => {
  await open(page, "/approvals?request=apr_mine_release");
  await expect(page).toHaveURL(/\/portal\/approvals\/apr_mine_release$/);
  await expect(page.getByRole("heading", { level: 1, name: /Put release 40/ })).toBeVisible();
});
