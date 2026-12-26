import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The data catalog for administrators (#3454 to #3456): scans, what they leave
// out, the descriptions of APIs, and imports from DataHub.

const main = (page: Page) => page.getByRole("main");
const button = (page: Page, name: string | RegExp) => main(page).getByRole("button", { name }).first();

async function open(page: Page, path = "") {
  await authenticate(page);
  await page.goto(`/portal/admin/catalog${path}`);
  await expect(page.getByRole("heading", { name: "Catalog", level: 1 })).toBeVisible();
}

test("a connection that failed is found first, understood and scanned again", async ({ page }) => {
  await open(page);
  await main(page).getByRole("link", { name: "acme-staging" }).press("Enter");
  const sheet = page.getByRole("dialog", { name: "acme-staging" });
  await expect(sheet.getByText("The last scan failed")).toBeVisible();
  await expect(sheet.getByText(/connection refused/)).toBeVisible();
  await sheet.getByRole("button", { name: "Scan this connection" }).press("Enter");
  await expect(sheet.getByText("The last scan was complete")).toBeVisible({ timeout: 15_000 });
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
});

test("a schema is left out of the catalog, and taken in again", async ({ page }) => {
  await open(page, "#settings");
  await expect(page).toHaveURL(/\/admin\/catalog\/settings$/);
  await button(page, "Exclude more items of acme-warehouse").click();
  const form = page.getByRole("dialog", { name: "Exclude more items" });
  await form.getByRole("combobox").fill("goods");
  await page.getByRole("option", { name: /^hive\.goods\b(?!\.)/ }).first().click();
  await page.keyboard.press("Escape");
  await form.getByRole("button", { name: "Exclude", exact: true }).click();
  await expect(main(page).getByText("hive.goods", { exact: true })).toBeVisible();
  await button(page, "Include hive.goods again").click();
  await expect(main(page).getByText("hive.goods", { exact: true })).toHaveCount(0);
});

test("a description is read as the scan found it", async ({ page }) => {
  await open(page, "/descriptions?q=billing");
  await main(page).getByRole("link", { name: "billing.yaml", exact: true }).click();
  const sheet = page.getByRole("dialog", { name: "billing.yaml" });
  await expect(sheet.getByText("listInvoices")).toBeVisible();
  const saved = page.waitForEvent("download");
  await sheet.getByRole("button", { name: "Download" }).click();
  expect((await saved).suggestedFilename()).toBe("billing.yaml");
});

test("an import with a wrong token says so at the token, keeps the address and then runs", async ({ page }) => {
  await open(page, "/import");
  await button(page, "Import from DataHub…").click();
  const form = page.getByRole("dialog", { name: "Import from DataHub" });
  await form.getByRole("radio", { name: /Other DataHub/ }).check();
  await form.getByRole("textbox", { name: "DataHub address" }).fill("https://datahub-new.example.com");
  await form.getByLabel("Access token", { exact: true }).fill("wrong-token");
  await page.keyboard.press("Enter");
  await expect(form.getByText(/DataHub rejected this token/)).toBeVisible();
  await expect(form.getByLabel("Access token", { exact: true })).toBeFocused();
  await expect(form.getByRole("textbox", { name: "DataHub address" })).toHaveValue("https://datahub-new.example.com");
  await form.getByLabel("Access token", { exact: true }).fill("right-token");
  await page.keyboard.press("Enter");
  const sheet = page.getByRole("dialog", { name: "Import from datahub-new.example.com" });
  await expect(sheet.getByText("The import is running")).toBeVisible();
  await expect(sheet.getByText(/Completed in/)).toBeVisible({ timeout: 20_000 });
});
