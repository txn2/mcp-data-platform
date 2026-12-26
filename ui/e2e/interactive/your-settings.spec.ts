import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Settings, Profile and the page in place of a section (#3433, #3434).

const PHONE = { width: 390, height: 844 };

async function open(page: Page, path: string, heading: string, before: Record<string, string> = {}) {
  await page.addInitScript((kept) => Object.entries(kept).forEach(([key, value]) => localStorage.setItem(key, value)), before);
  await authenticate(page);
  await page.goto(`/portal${path}`);
  await expect(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible();
}

test("emails are chosen with the keyboard, and one press for all can be taken back", async ({ page }) => {
  await open(page, "/settings", "Settings");
  await page.getByRole("radio", { name: "Mentions: Immediately" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("radio", { name: "Mentions: Daily summary" })).toBeChecked();
  await expect(page.getByRole("row", { name: /^Mentions/ }).getByText("Saved")).toBeVisible();
  await page.getByRole("radio", { name: "All notifications: No email" }).check();
  await expect(page.getByRole("radio", { name: "Shares: No email" })).toBeChecked();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("radio", { name: "Shares: Daily summary" })).toBeChecked();
  await expect(page.getByRole("radio", { name: "Mentions: Daily summary" })).toBeChecked();
});

test("a key is made on a phone, copied, and revoked", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.setViewportSize(PHONE);
  await open(page, "/settings", "Settings");
  await page.getByRole("button", { name: "API keys" }).click();
  await page.getByRole("button", { name: "New API key…" }).click();
  await page.getByRole("textbox", { name: "Name" }).fill("Planning sheet");
  await page.getByRole("button", { name: "Create key" }).click();
  const once = page.getByRole("dialog", { name: "Your new API key" });
  await once.getByRole("button", { name: "Done" }).click();
  await page.getByRole("button", { name: "Cancel" }).click();
  await once.getByRole("button", { name: "Copy key" }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^example0000/);
  await once.getByRole("button", { name: "Done" }).click();
  await expect(once).toBeHidden();
  await page.getByRole("button", { name: "Revoke Planning sheet" }).click();
  await page.getByRole("button", { name: "Revoke key" }).click();
  await expect(page.getByText("“Planning sheet” is revoked")).toBeVisible();
  await expect(page.getByRole("button", { name: "Revoke Planning sheet" })).toBeHidden();
});

test("a mailbox password that does not work says so, and the right one does", async ({ page }) => {
  await open(page, "/profile", "Profile");
  const enter = async (button: string, password: string) => {
    await page.getByRole("button", { name: button }).first().click();
    await page.getByRole("textbox", { name: "Mailbox password" }).fill(password);
    await page.getByRole("button", { name: "Save and test" }).click();
  };
  await enter("Enter password…", "wrong one");
  await expect(page.getByText("The mail server rejected the password.")).toBeVisible();
  await enter("Replace password…", "example-only");
  await expect(page.getByText("Password saved")).toBeVisible();
});

test("a section that somebody does not have is asked for where it is refused", async ({ page }) => {
  await open(page, "/scratch-tables", "You do not have access to Scratch tables", { "mock-persona": "analyst", "mock-portal": '{"scratch_tables":"none"}' });
  await page.getByRole("textbox", { name: "Reason" }).fill("For the stock count.");
  await page.getByRole("button", { name: "Request access" }).click();
  await expect(page.getByText(/^Requested just now/)).toBeVisible();
  await page.getByRole("button", { name: "Withdraw request" }).click();
  await expect(page.getByRole("button", { name: "Request access" })).toBeVisible();
});
