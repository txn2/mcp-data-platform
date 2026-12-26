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
  await page.getByRole("radio", { name: "Mentions: At once" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("radio", { name: "Mentions: Once a day" })).toBeChecked();
  await expect(page.getByRole("row", { name: /^Mentions/ }).getByText("Saved")).toBeVisible();
  await page.getByRole("radio", { name: "All of them: No email" }).check();
  await expect(page.getByRole("radio", { name: "Shares: No email" })).toBeChecked();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("radio", { name: "Shares: Once a day" })).toBeChecked();
  await expect(page.getByRole("radio", { name: "Mentions: Once a day" })).toBeChecked();
});

test("a key is made on a phone, copied, and revoked", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.setViewportSize(PHONE);
  await open(page, "/settings", "Settings");
  await page.getByRole("button", { name: "API keys" }).click();
  await page.getByRole("button", { name: "Make a key…" }).click();
  await page.getByRole("textbox", { name: "Name" }).fill("Planning sheet");
  await page.getByRole("button", { name: "Make the key" }).click();
  const once = page.getByRole("dialog", { name: "Your new key" });
  await once.getByRole("button", { name: "Done" }).click();
  await page.getByRole("button", { name: "Go back" }).click();
  await once.getByRole("button", { name: "Copy Key" }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^example0000/);
  await once.getByRole("button", { name: "Done" }).click();
  await expect(once).toBeHidden();
  await page.getByRole("button", { name: "Revoke Planning sheet" }).click();
  await page.getByRole("button", { name: "Revoke the key" }).click();
  await expect(page.getByText("“Planning sheet” is revoked")).toBeVisible();
  await expect(page.getByRole("button", { name: "Revoke Planning sheet" })).toBeHidden();
});

test("a mailbox password that does not work says so, and the right one does", async ({ page }) => {
  await open(page, "/profile", "Profile");
  const enter = async (button: string, password: string) => {
    await page.getByRole("button", { name: button }).first().click();
    await page.getByRole("textbox", { name: "Password of the mailbox" }).fill(password);
    await page.getByRole("button", { name: "Save and try it" }).click();
  };
  await enter("Enter the password…", "wrong one");
  await expect(page.getByText("The mailbox did not accept the password.")).toBeVisible();
  await enter("Replace the password…", "example-only");
  await expect(page.getByText("The password works.")).toBeVisible();
});

test("a section that somebody does not have is asked for where it is refused", async ({ page }) => {
  await open(page, "/scratch-tables", "You do not have Scratch tables", { "mock-persona": "analyst", "mock-portal": '{"scratch_tables":"none"}' });
  await page.getByRole("textbox", { name: "Why do you need access?" }).fill("For the stock count.");
  await page.getByRole("button", { name: "Ask for access" }).click();
  await expect(page.getByText(/You asked/)).toBeVisible();
  await page.getByRole("button", { name: "Take it back" }).click();
  await expect(page.getByRole("button", { name: "Ask for access" })).toBeVisible();
});
