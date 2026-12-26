import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// What an asset or a file was made by (#1569), and the way there and back.

test("an asset names the automation that made it and the person who changed it", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-001?tab=links");
  const made = page.getByRole("list", { name: "Created by" });
  await expect(made.getByRole("listitem").filter({ hasText: "daily-sales-report" })).toContainText("Created this item and saved 41 versions");
  await expect(made.getByRole("listitem").filter({ hasText: "Edited this item" })).toHaveCount(1);
  await made.getByRole("link", { name: "daily-sales-report" }).click();
  await expect(page).toHaveURL(/\/portal\/automations\/script-001$/);

  await page.goto("/portal/automations/script-001/files");
  await page.getByRole("link", { name: "weekly-sales.csv" }).click();
  await expect(page).toHaveURL(/\/portal\/assets\/ast-001$/);
});

test("a file that an automation wrote and that is gone stays listed without a link", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/automations/script-001/files");
  const gone = page.getByRole("row").filter({ hasText: /deleted/i });
  await expect(gone).toHaveCount(1);
  await expect(gone.getByRole("link")).toHaveCount(0);
});

test("an automation that was deleted is named and leads nowhere", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-004?tab=links");
  const made = page.getByRole("list", { name: "Created by" });
  await expect(made).toContainText("quarterly-rollup");
  await expect(made).toContainText("It was deleted, so this asset is no longer updated.");
  await expect(made.getByRole("link")).toHaveCount(0);
});

test("a file names the automation that writes it", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/resources/res-029?tab=details");
  await page.getByRole("list", { name: "Created by" }).getByRole("link", { name: "warehouse-freshness" }).click();
  await expect(page).toHaveURL(/\/portal\/automations\/script-003$/);
});
