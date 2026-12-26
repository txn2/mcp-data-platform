import { expect, test } from "@playwright/test";
import { failing, fitsPhone, openAdmin } from "./helpers/access";

// OAuth clients (#3487): a program that signs people in is registered, and
// taken away after it is said whom that signs out.

test("a client is registered, and its secret is shown once", async ({ page }) => {
  await openAdmin(page, "oauth-clients", "OAuth clients");
  await page.getByRole("button", { name: "Register a client" }).press("Enter");
  await page.getByRole("dialog").getByLabel(/^Name/).fill("Desk app");
  await page.getByLabel("Redirect URI 1").fill("https://desk.example.com/cb");
  await page.keyboard.press("Enter");
  const once = page.getByRole("dialog", { name: "The client is registered" });
  await expect(once.getByRole("group", { name: "Client secret" })).toContainText("example-secret-shown-once");
  await once.getByRole("button", { name: "Done" }).click();
  await expect(page.getByText("Close without copying?")).toBeVisible();
});

test("a client that was not revoked still works, and the question says why", async ({ page }) => {
  await failing(page, "DELETE", "/oauth-clients/");
  await openAdmin(page, "oauth-clients?q=gemini", "OAuth clients");
  await page.getByRole("button", { name: "Actions for Gemini" }).click();
  await page.getByRole("menuitem", { name: "Revoke…" }).click();
  const ask = page.getByRole("dialog", { name: "Revoke “Gemini”?" });
  await expect(ask).toContainText("34 people are signed in through it.");
  await ask.getByRole("button", { name: "Revoke" }).click();
  await expect(ask).toContainText("the database did not answer");
  await ask.getByRole("button", { name: /^(Keep|Cancel|Leave)/ }).click();
  await expect(page.getByRole("row").filter({ hasText: "Gemini" })).not.toContainText("Revoked");
});

test("the list fits a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "oauth-clients", "OAuth clients");
  await expect(page.getByRole("main").getByRole("link", { name: /^Claude/ })).toBeVisible();
  await fitsPhone(page);
});
