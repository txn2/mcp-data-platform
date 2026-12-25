import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Assets, Trash, collections, views and tags (#3354 to #3358, #3363, #3365,
// #3449, #3450, #3452), against the mock portal.

const toast = (page: Page) => page.locator("[data-slot=toast]");
const asset = (page: Page, name: string) => page.getByRole("link", { name, exact: true });

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(`/portal${path}`);
}

const fromRow = async (page: Page, name: string, item: string | RegExp) => {
  await page.getByRole("button", { name: `Actions for ${name}` }).click();
  await page.getByRole("menuitem", { name: item }).click();
};

const find = (page: Page, text: string) => page.getByRole("searchbox").first().fill(text);

test("an asset is found by a word, and Back returns to the same list", async ({ page }) => {
  await open(page, "/assets");
  await find(page, "inventory report");
  await expect(page).toHaveURL(/q=inventory/);
  await asset(page, "Weekly Inventory Report").click();
  await expect(page.getByRole("heading", { name: "Weekly Inventory Report", level: 1 }).first()).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("searchbox").first()).toHaveValue("inventory report");
  await expect(asset(page, "Weekly Inventory Report")).toBeVisible();
});

test("an address of the old list still opens what it named", async ({ page }) => {
  const read = page.waitForRequest(/\/assets\/list\?.*f\.starred=yes/);
  await open(page, "/assets?starred=1");
  await read;
  await expect(asset(page, "Q4 Revenue Dashboard")).toBeVisible();
});

test("an asset goes to Trash and comes back as it was", async ({ page }) => {
  await open(page, "/assets?q=inventory+report");
  await fromRow(page, "Weekly Inventory Report", /^(Delete|Move to Trash)/);
  await page.getByRole("dialog").getByRole("button", { name: "Move to Trash" }).click();
  await expect(asset(page, "Weekly Inventory Report")).toHaveCount(0);
  await page.getByRole("tab", { name: "Trash" }).click();
  await expect(page).toHaveURL(/\/portal\/trash/);
  await find(page, "inventory report");
  await page.getByRole("button", { name: "Restore Weekly Inventory Report" }).click();
  await expect(page.getByText("“Weekly Inventory Report” was restored to Assets.")).toBeVisible();
  await page.getByRole("button", { name: "Open it" }).click();
  await expect(page.getByRole("heading", { name: "Weekly Inventory Report", level: 1 }).first()).toBeVisible();
});

test("deleting for good is a second question that names what is lost", async ({ page }) => {
  await open(page, "/trash");
  const row = page.getByRole("button", { name: /^Actions for / }).first();
  const name = (await row.getAttribute("aria-label"))!.replace("Actions for ", "");
  await row.click();
  await page.getByRole("menuitem", { name: "Delete permanently…" }).click();
  const asked = page.getByRole("dialog", { name: /^Permanently delete/ });
  await expect(asked).toContainText("This cannot be undone.");
  await asked.getByRole("button", { name: "Keep it" }).click();
  await expect(page.getByRole("button", { name: `Actions for ${name}`, exact: true })).toBeVisible();
  await row.click();
  await page.getByRole("menuitem", { name: "Delete permanently…" }).click();
  await asked.getByRole("button", { name: "Delete permanently" }).click();
  await expect(toast(page)).toContainText("permanently deleted");
  await expect(page.getByRole("button", { name: `Actions for ${name}`, exact: true })).toHaveCount(0);
});

test("a collection is made, filled with the keyboard and saved", async ({ page }) => {
  await open(page, "/collections");
  await page.getByRole("button", { name: "New collection" }).click();
  await page.getByRole("dialog").getByRole("textbox", { name: "Name" }).fill("For the visit on Friday");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/collections\/[^/]+\/edit$/);
  await page.getByRole("button", { name: "Add a section" }).click();
  await page.getByRole("button", { name: /^Add assets/ }).first().click();
  const sheet = page.getByRole("dialog", { name: "Add assets" });
  await sheet.getByRole("combobox", { name: /^Assets/ }).fill("inventory");
  await page.getByRole("option", { name: /Weekly Inventory Report/ }).click();
  await page.keyboard.press("Escape");
  await sheet.getByRole("button", { name: "Add to section" }).click();
  await page.keyboard.press("ControlOrMeta+s");
  await expect(page.getByText("Saved", { exact: true })).toBeVisible();
});

test("a view opens as a board and leads to its assets", async ({ page }) => {
  await open(page, "/views");
  await page.locator('a[href$="/views/view-001"]').first().click();
  await expect(page).toHaveURL(/\/views\/view-001/);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.getByRole("button", { name: "Sales Pipeline Chart", exact: true }).or(page.getByRole("link", { name: "Sales Pipeline Chart", exact: true })).first().click();
  await expect(page).toHaveURL(/\/portal\/assets\//);
});

test("one of several similar assets is kept, and the others are marked as outdated", async ({ page }) => {
  await open(page, "/duplicates");
  await page.getByRole("table", { name: "Which one to keep" }).first().getByRole("radio").nth(1).check();
  await page.getByRole("button", { name: /^Mark .* as outdated$/ }).first().click();
  await expect(toast(page)).toBeVisible();
});

test("a tag is renamed on every asset, after the form says what happens", async ({ page }) => {
  await open(page, "/admin/tags");
  const row = page.getByRole("button", { name: /^Actions for / }).first();
  const name = (await row.getAttribute("aria-label"))!.replace("Actions for ", "");
  await row.click();
  await page.getByRole("menuitem", { name: "Rename…" }).click();
  const sheet = page.getByRole("dialog", { name: "Rename the tag" });
  await sheet.getByRole("textbox", { name: "New name" }).fill("harbor-visit");
  await sheet.getByRole("button", { name: "Rename" }).click();
  await expect(toast(page)).toContainText(`“${name}” is now “harbor-visit”`);
  await find(page, "harbor-visit");
  await expect(page.getByRole("link", { name: "harbor-visit", exact: true })).toBeVisible();
});

test("an administrator gives an asset to another owner", async ({ page }) => {
  await open(page, "/admin/assets?q=inventory+report");
  await fromRow(page, "Weekly Inventory Report", "Change the owner…");
  const sheet = page.getByRole("dialog", { name: "Change the owner" });
  await sheet.getByRole("combobox").first().fill("emily");
  await page.getByRole("option", { name: /Emily Watson/ }).click();
  await sheet.getByRole("button", { name: /^(Change|Give)/ }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByText(/Emily Watson/).first()).toBeVisible();
});

test("lists fit a phone, without a table and with nothing past the edge", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await authenticate(page);
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ["/assets", "/collections", "/views", "/unused", "/duplicates", "/trash", "/resources", "/admin/assets", "/admin/tags"]) {
    await page.goto(`/portal${path}`);
    await expect(page.getByRole("main").getByRole("listitem").first(), path).toBeVisible();
    await expect(page.locator("table:visible"), path).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), path).toBeLessThanOrEqual(1);
  }
});
