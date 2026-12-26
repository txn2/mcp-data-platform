import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Where the automations of an application answer (#2822, #3370).

test("an application whose automations answer no request says so", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/applications/app-intake/overview");
  await expect(page.getByRole("region", { name: "prod" })).toContainText("No web address of its own");
});

test("each environment has its address, and the window lists every one", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/applications/app-shop/overview");
  const prod = page.getByRole("region", { name: "prod" });
  await expect(prod.getByRole("link", { name: /example/ }).first()).toHaveAttribute("href", /^https:\/\//);
  await prod.getByRole("button", { name: /endpoint/i }).first().click();
  await expect(page.getByRole("dialog")).toContainText("orders");
});
