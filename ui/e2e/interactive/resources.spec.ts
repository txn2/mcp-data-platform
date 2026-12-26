import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Finding, adding, moving and deleting files (#3349 to #3353), against the
// mock portal.

const toast = (page: Page) => page.locator("[data-slot=toast]");
const rowOf = (page: Page, name: string) => page.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });

async function open(page: Page, path = "") {
  await authenticate(page);
  await page.goto(`/portal/resources${path}`);
}

const fromRow = async (page: Page, name: string, item: string) => {
  await page.getByRole("button", { name: `Actions for ${name}` }).click();
  await page.getByRole("menuitem", { name: item }).click();
};

test("a word finds files in every library, and each says where it is", async ({ page }) => {
  await open(page, "/lib/global/documentation");
  await page.getByRole("searchbox", { name: "Search in all of Resources" }).fill("runbook");
  await expect(page).toHaveURL(/q=runbook/);
  await expect(rowOf(page, "ETL Runbook")).toContainText("runbooks");
  await page.getByRole("link", { name: "ETL Runbook", exact: true }).click();
  await expect(page).toHaveURL(/\/portal\/resources\/res-005/);
  await expect(page.getByRole("heading", { name: "ETL Runbook", level: 1 }).first()).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("searchbox")).toHaveValue("runbook");
});

test("a folder opens with the keyboard, and Backspace goes back up", async ({ page }) => {
  await open(page, "/lib/global");
  await page.getByRole("link", { name: "documentation", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/lib\/global\/documentation$/);
  await page.getByRole("link", { name: "SQL Style Guide", exact: true }).focus();
  await page.keyboard.press("Backspace");
  await expect(page).toHaveURL(/\/lib\/global$/);
});

test("files are uploaded into the folder that is open", async ({ page }) => {
  await open(page, "/lib/global/documentation");
  await page.getByRole("button", { name: "Upload", exact: true }).click();
  const sheet = page.getByRole("dialog", { name: "Upload to “documentation”" });
  const chooser = page.waitForEvent("filechooser");
  await sheet.getByRole("button", { name: /Choose files/ }).click();
  await (await chooser).setFiles([{ name: "opening-hours.csv", mimeType: "text/csv", buffer: Buffer.from("store,from,to\nHarbor Street,8,20\n") }]);
  await expect(sheet.getByText("opening-hours.csv").first()).toBeVisible();
  await sheet.getByRole("button", { name: /^Upload/ }).click();
  await sheet.getByRole("button", { name: "Show them" }).click();
  await expect(page.getByRole("link", { name: /opening.hours/i }).first()).toBeVisible();
});

test("a file moves to another folder and back with Undo", async ({ page }) => {
  await open(page, "/lib/global/documentation");
  await fromRow(page, "SQL Style Guide", "Move to…");
  const sheet = page.getByRole("dialog", { name: /^Move/ });
  await sheet.getByRole("combobox", { name: /^Folder/ }).click();
  await page.getByRole("option", { name: /^onboarding/ }).first().click();
  await sheet.getByRole("button", { name: "Move here" }).click();
  await expect(toast(page)).toContainText("moved to “onboarding”");
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toHaveCount(0);
  await toast(page).getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toBeVisible();
});

test("a deleted file is in Trash and comes back to its folder", async ({ page }) => {
  await open(page, "/lib/global/documentation");
  await fromRow(page, "SQL Style Guide", "Delete…");
  await page.getByRole("dialog").getByRole("button", { name: "Move to Trash" }).click();
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toHaveCount(0);
  await toast(page).getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toBeVisible();
});

test("a new version keeps the address, and the one before stays", async ({ page }) => {
  await open(page, "/res-001?tab=versions");
  await page.getByRole("button", { name: "New version…" }).click();
  const sheet = page.getByRole("dialog");
  const chooser = page.waitForEvent("filechooser");
  await sheet.getByRole("button", { name: "Choose a file" }).click();
  await (await chooser).setFiles([{ name: "sql-style-guide.md", mimeType: "text/markdown", buffer: Buffer.from("# SQL Style Guide\n\nOne word: short.\n") }]);
  await sheet.getByRole("button", { name: "Make it the new version" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page).toHaveURL(/\/resources\/res-001/);
  await expect(page.getByRole("button", { name: "Open version 3" })).toBeVisible();
});

test("a list that cannot be read says so, and Try again reads it", async ({ page }) => {
  await authenticate(page);
  await page.addInitScript(() => {
    const native = window.fetch.bind(window);
    let fails = true;
    window.addEventListener("answers", () => { fails = false; });
    window.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      if (fails && /\/api\/v1\/portal\/resources\/list/.test(url)) {
        return Promise.resolve(new Response("{}", { status: 500 }));
      }
      return native(input, init);
    };
  });
  await page.goto("/portal/resources/lib/global/documentation");
  await expect(page.getByText("The files could not be loaded")).toBeVisible({ timeout: 20_000 });
  await page.evaluate(() => window.dispatchEvent(new Event("answers")));
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toBeVisible();
});

test("an address from before still opens its folder", async ({ page }) => {
  const read = page.waitForRequest(/\/resources\/list\?.*f\.tag=sql/);
  await open(page, "/lib/global/documentation?tag=sql");
  await read;
  await expect(page.getByRole("link", { name: "SQL Style Guide", exact: true })).toBeVisible();
});
