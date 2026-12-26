import { expect, test } from "@playwright/test";
import { failing, fitsPhone, openAdmin, pick } from "./helpers/access";

// Keys (#3486): a key is made after its access is told, and shown once.

test("a new key says what it can do, is shown once, and asks before it is lost", async ({ page }) => {
  await openAdmin(page, "keys", "Keys");
  await page.getByRole("button", { name: "New key" }).click();
  await page.getByLabel(/^Name/).fill("loyalty-import");
  await pick(page, "Persona", "nightly", /Nightly imports/);
  await expect(page.getByText(/Persona: Nightly imports\. \d+ of \d+ tools/)).toBeVisible();
  await page.getByRole("button", { name: "Create key" }).click();
  const once = page.getByRole("dialog", { name: "Key created" });
  await expect(once).toContainText("Copy the key now. It cannot be shown again.");
  const value = await once.getByRole("group", { name: "Key" }).locator("code").textContent();
  await page.keyboard.press("Escape");
  const ask = page.getByRole("alertdialog", { name: "Close without copying?" }).or(page.getByRole("dialog", { name: "Close without copying?" }));
  await expect(ask).toBeVisible();
  await ask.getByRole("button", { name: "Close", exact: true }).click();
  await expect(once).toHaveCount(0);
  await page.getByRole("searchbox", { name: /^Search by/ }).fill("loyalty-import");
  await expect(page.getByRole("main").getByRole("link", { name: "loyalty-import" })).toBeVisible();
  await expect(page.locator("body")).not.toContainText(value!);
});

test("a key that was not made says so and keeps the form", async ({ page }) => {
  await failing(page, "POST", "/api-keys");
  await openAdmin(page, "keys", "Keys");
  await page.getByRole("button", { name: "New key" }).click();
  await page.getByLabel(/^Name/).fill("loyalty-import");
  await pick(page, "Persona", "nightly", /Nightly imports/);
  await page.getByRole("button", { name: "Create key" }).click();
  await expect(page.getByText(/The key could not be created: the database did not answer/)).toBeVisible();
  await expect(page.getByLabel(/^Name/)).toHaveValue("loyalty-import");
});

test("a key opens and closes by keyboard, and fits a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "keys", "Keys");
  await fitsPhone(page);
  await page.getByRole("main").getByRole("searchbox").fill("Nightly export");
  await expect(page).toHaveURL(/q=Nightly/);
  const link = page.getByRole("main").getByRole("link", { name: /^Nightly export/ }).first();
  await link.press("Enter");
  await expect(page.getByRole("dialog", { name: /Nightly export/ })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(link).toBeFocused();
});
