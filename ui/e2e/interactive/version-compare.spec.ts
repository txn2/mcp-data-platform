import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// The versions of an asset (#2600, #3364): what changed, looking at an earlier
// one, and going back to it.

test("what changed in a version is shown in words, and in code on asking", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-001?tab=versions");
  await page.getByRole("button", { name: "What changed in version 5" }).click();
  const compared = page.getByTestId("version-compare");
  const lines = compared.getByTestId("version-compare-lines");
  await expect(compared.getByTestId("version-compare-stats")).toHaveText("1 added, 1 removed");
  await expect(lines).not.toContainText("</");
  await compared.getByText("Code", { exact: true }).click();
  await expect(lines).toContainText("</");
});

test("an earlier version is looked at under its own address, and made current again", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-001?tab=versions");
  await page.getByRole("button", { name: "Open version 3" }).click();
  await expect(page).toHaveURL(/version=3/);
  await expect(page.getByText("You are viewing version 3,")).toBeVisible();
  await expect(page.getByRole("button", { name: "Download version 3" })).toBeVisible();
  await page.getByRole("button", { name: "Go back to version 3…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: /^Go back/ }).click();
  await expect(page).not.toHaveURL(/version=3/);
  await expect(page.locator("[data-slot=toast]")).toContainText("Version 3 is current again");
});
