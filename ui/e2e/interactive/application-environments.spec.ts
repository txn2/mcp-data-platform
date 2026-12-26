import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// The places an application runs in (#3370, #3371), against the mock portal's
// "shop" (dev and prod) and "warehouse" (prod only, its code names its schema).

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(`/portal/applications${path}`);
}

test("an environment is added between the others, with tables of its own", async ({ page }) => {
  await open(page, "/app-shop/overview");
  await page.getByRole("button", { name: "Add environment…" }).click();
  const window = page.getByRole("dialog", { name: "Add environment" });
  await window.getByRole("textbox", { name: /^Name(?! of)/ }).fill("Staging");
  await expect(window.getByRole("list", { name: "Environment order" }).getByRole("listitem")).toHaveText(["dev", "staging", "prod"]);
  await window.getByRole("button", { name: "Add environment", exact: true }).click();
  await expect(window).toHaveCount(0);
  await expect(page.getByRole("region", { name: "staging" })).toBeVisible();
});

test("a promotion says what it does before it does it", async ({ page }) => {
  await open(page, "/app-shop/overview");
  await page.getByRole("button", { name: /^Promote release 15 to prod/ }).click();
  const window = page.getByRole("dialog");
  await expect(window).toContainText("prod runs release 14 now");
  await expect(window.getByRole("list", { name: "What changes in prod" })).toContainText("Migration 47");
  await expect(window).toContainText("No data is copied. prod keeps its variables and its data.");
  await window.getByRole("button", { name: "Promote to prod", exact: true }).click();
  await expect(window.getByText("prod runs release 15")).toBeVisible({ timeout: 20_000 });
});

test("code that names its schema is prepared first", async ({ page }) => {
  await open(page, "/app-warehouse/overview");
  await page.getByRole("button", { name: "Review the changes…" }).click();
  const window = page.getByRole("dialog");
  await expect(window.getByRole("list", { name: "Files that change" })).toContainText("Load orders");
  await window.getByRole("button", { name: "Show the changes" }).first().click();
  await expect(window.getByRole("button", { name: "Hide the changes" })).toBeVisible();
  await window.getByRole("switch", { name: "I checked the text above" }).click();
  await window.getByRole("button", { name: "Save changes to 4 files" }).click();
  await expect(page.getByRole("dialog", { name: "Next steps" })).toBeVisible({ timeout: 20_000 });
});

test("the sign-in service is checked with its secret, which is never shown", async ({ page }) => {
  await open(page, "/app-shop/overview");
  await page.getByRole("button", { name: "More actions for dev" }).click();
  await page.getByRole("menuitem", { name: /^Change sign-in/ }).click();
  const window = page.getByRole("dialog", { name: "Sign-in for dev" });
  await expect(window.getByRole("list", { name: "Addresses for the sign-in service" })).toContainText("/_auth/app/callback");
  await window.getByRole("button", { name: "Test the connection" }).click();
  await expect(window).toContainText(/works|knows/);
});
