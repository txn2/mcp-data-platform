import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Scratch tables (#3430 to #3432): finding a table and its name, making one
// from a file, bringing one up to date, and cleaning up.

const PHONE = { width: 390, height: 844 };

async function open(page: Page, path: string, heading: string) {
  await authenticate(page);
  await page.goto(`/portal/scratch-tables${path}`);
  await expect(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible();
}

test("a table is found by the name of its file, by keyboard, and its name is copied", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await open(page, "", "Scratch tables");
  await page.getByRole("searchbox").fill("Customer survey");
  await expect(page).toHaveURL(/q=Customer/);
  await page.getByRole("main").getByRole("link", { name: "analyst_customer_survey" }).press("Enter");
  await expect(page.getByText("Quick at the till")).toBeVisible();
  await page.getByRole("button", { name: "Copy the name" }).press("Enter");
  await expect(page.getByText("“scratch.uploads.analyst_customer_survey” is copied")).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("scratch.uploads.analyst_customer_survey");
  await page.goBack();
  await expect(page).toHaveURL(/scratch-tables\?q=Customer/);
});

test("a table is made from a file on a phone, with a type for a column", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "", "Scratch tables");
  await page.getByRole("button", { name: "Make a table" }).click();
  await page.getByRole("combobox", { name: "File" }).click();
  await page.getByRole("option", { name: /Weekly sales by store/ }).click();
  await page.getByRole("combobox", { name: "Connection" }).click();
  await page.getByRole("option", { name: /Warehouse/ }).click();
  const sheet = page.getByRole("dialog");
  await sheet.getByRole("checkbox", { name: /Change names or types/ }).check();
  await expect(sheet.getByRole("combobox", { name: "Column 3, type" })).toHaveText("Date");
  await sheet.getByRole("button", { name: "Make the table" }).click();
  await expect(page.getByRole("heading", { name: "analyst_weekly_sales_by_store", level: 1 })).toBeVisible();
});

test("an old table is brought up to date, and a table is removed after a question", async ({ page }) => {
  await open(page, "/reg_7b3d90", "analyst_glossary");
  await page.getByRole("button", { name: "Update to version 5" }).click();
  await expect(page.getByText("Newest version").or(page.getByText("Kept at one version")).first()).toBeVisible();
  await page.getByRole("button", { name: "More for this table" }).click();
  await page.getByRole("menuitem", { name: "Remove the table…" }).click();
  await page.getByRole("button", { name: "Remove the table" }).click();
  await expect(page.getByRole("heading", { name: "Scratch tables", level: 1 })).toBeVisible();
});

test("a long name stays in its own column", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await open(page, "?q=regional", "Scratch tables");
  const row = page.getByRole("row").filter({ has: page.getByRole("link", { name: /^regional_operations/ }) });
  const [name, next] = await Promise.all([row.getByRole("link").first().boundingBox(), row.getByRole("cell").nth(1).boundingBox()]);
  expect(name!.x + name!.width).toBeLessThanOrEqual(next!.x + 1);
});

test("an administrator removes what is left over on a connection", async ({ page }) => {
  await open(page, "/reconcile", "Scratch tables");
  await page.getByRole("checkbox", { name: /Select all 4/ }).check();
  await page.getByRole("button", { name: "Remove 4…" }).click();
  await page.getByRole("button", { name: "Remove 4", exact: true }).click();
  await expect(page.getByText("4 removed.")).toBeVisible();
  await expect(page.getByText("Made outside this portal. It is not touched here.")).toBeVisible();
});
