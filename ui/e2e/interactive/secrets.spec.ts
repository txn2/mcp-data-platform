import { expect, test } from "@playwright/test";
import { failing, fitsPhone, openAdmin, pick } from "./helpers/access";

// Secrets (#3488, #3489): a value is entered and never shown again.

test("a new secret is saved, and its value is nowhere on the page after", async ({ page }) => {
  await openAdmin(page, "secrets", "Secrets");
  await page.getByRole("button", { name: "New secret" }).click();
  await page.getByLabel(/^Name/).fill("warehouse-key");
  await page.getByLabel(/^Value/).fill("example-value-123");
  await pick(page, /^Where it may be sent/, "acme-warehouse", /acme-warehouse/, true);
  await page.getByRole("button", { name: "Save the secret" }).click();
  await expect(page.getByRole("heading", { name: "warehouse-key", level: 1 })).toBeVisible();
  expect(await page.content()).not.toContain("example-value-123");
});

test("what a destination takes with it is said before the change is saved, by keyboard", async ({ page }) => {
  await openAdmin(page, "secrets/shop-key", "shop-key");
  await page.getByRole("button", { name: "Change where it may be sent" }).press("Enter");
  const sheet = page.getByRole("dialog", { name: /Where it may be sent/ });
  await sheet.getByRole("button", { name: "Remove acme-shop" }).press("Enter");
  await expect(sheet.getByText("acme-shop uses it now.")).toBeVisible();
  await sheet.getByRole("button", { name: "Cancel" }).click();
  await expect(sheet).toHaveCount(0);
});

test("a secret that was not saved keeps the form", async ({ page }) => {
  await failing(page, "PUT", "/secrets/");
  await openAdmin(page, "secrets", "Secrets");
  await page.getByRole("button", { name: "New secret" }).click();
  await page.getByLabel(/^Name/).fill("warehouse-key");
  await page.getByLabel(/^Value/).fill("example-value-123");
  await pick(page, /^Where it may be sent/, "acme-warehouse", /acme-warehouse/, true);
  await page.getByRole("button", { name: "Save the secret" }).click();
  await expect(page.getByText(/the database did not answer/)).toBeVisible();
  await expect(page.getByLabel(/^Name/)).toHaveValue("warehouse-key");
});

test("the list and one secret fit a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "secrets", "Secrets");
  await fitsPhone(page);
  await page.goto("/portal/admin/secrets/shop-key");
  await expect(page.getByRole("heading", { name: "shop-key", level: 1 })).toBeVisible();
  await fitsPhone(page);
});
