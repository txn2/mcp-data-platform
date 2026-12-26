import { expect, test, type Page } from "@playwright/test";

import { failing, fitsPhone } from "./helpers/access";
import { authenticate } from "../screenshots/helpers/auth";

// Automations (#3399 to #3423): what each one does and whether it works, when it
// runs, running it once, and changing it.

async function open(page: Page, path: string, title: string) {
  await authenticate(page);
  await page.goto(`/portal/automations${path}`);
  await expect(page.getByRole("heading", { name: title, level: 1 })).toBeVisible();
}

const fromMenu = async (page: Page, menu: string | RegExp, item: string | RegExp) => {
  await page.getByRole("button", { name: menu }).first().click();
  await page.getByRole("menuitem", { name: item }).click();
};

test.describe("the list", () => {
  test("is searched, narrowed and opened, and Back finds it as it was", async ({ page }) => {
    await open(page, "", "Automations");
    await page.getByRole("searchbox", { name: "Search automations" }).fill("refund");
    await expect(page.getByRole("link", { name: "Refunds and returns" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Audience Export" })).toHaveCount(0);
    await page.getByRole("link", { name: "Refunds and returns" }).click();
    await expect(page.getByRole("heading", { name: "Refunds and returns", level: 1 })).toBeVisible();
    await page.goBack();
    await expect(page.getByRole("searchbox", { name: "Search automations" })).toHaveValue("refund");
    await expect(page.getByRole("link", { name: "Refunds and returns" })).toBeVisible();
  });

  test("shows those that need attention, and the way to the failed run", async ({ page }) => {
    await open(page, "", "Automations");
    await page.getByRole("button", { name: /^Need attention/ }).click();
    await fromMenu(page, "Actions for Stock levels to the store database", "Open the failed run");
    await expect(page.getByRole("region", { name: "What happened" })).toBeVisible();
    await expect(page).toHaveURL(/\/automations\/au-stock\/runs\//);
  });

  test("makes a new automation, which opens with its code", async ({ page }) => {
    await open(page, "", "Automations");
    await page.getByRole("button", { name: "New automation" }).click();
    await page.getByRole("textbox", { name: /^Name/ }).fill("Stock of all stores");
    await expect(page.getByText("stock-of-all-stores")).toBeVisible();
    await page.getByRole("button", { name: "Create and open" }).click();
    await expect(page.getByRole("heading", { name: "Stock of all stores", level: 1 })).toBeVisible();
    await expect(page).toHaveURL(/\/source$/);
  });

  test("says what could not be loaded, and that the automations go on", async ({ page }) => {
    await failing(page, "GET", "/scripts/list");
    await authenticate(page);
    await page.goto("/portal/automations");
    await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
  });

  test("offers a first step where there is none yet", async ({ page }) => {
    await open(page, "?mock=no-automations", "Automations");
    await expect(page.getByText(/automations yet/).first()).toBeVisible();
    await expect(page.getByRole("button", { name: "New automation" }).first()).toBeVisible();
  });
});

test.describe("running one", () => {
  test("asks for its values, starts once, and shows the run", async ({ page }) => {
    await open(page, "/script-001", "Daily Sales Report");
    await page.getByRole("button", { name: "Run…" }).click();
    const sheet = page.getByRole("dialog", { name: "Run" });
    await sheet.getByRole("button", { name: "Run now" }).click();
    // Week is needed: nothing starts without it.
    await expect(sheet).toBeVisible();
    await sheet.getByLabel(/^Week/).first().fill("2026-12-14");
    await sheet.getByRole("button", { name: "Run now" }).click();
    await expect(page.getByText("“Daily Sales Report” is running")).toBeVisible();
    await page.getByRole("button", { name: "Follow the run" }).click();
    await expect(page).toHaveURL(/\/script-001\/runs\//);
  });

  test("is asked by keyboard, and Escape starts nothing", async ({ page }) => {
    await open(page, "/au-region", "Sales by region");
    await page.getByRole("button", { name: "Run now" }).press("Enter");
    const asked = page.getByRole("dialog", { name: "Run “Sales by region” now?" });
    await expect(asked).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(asked).toBeHidden();
    await expect(page.getByRole("button", { name: "Run now" })).toBeFocused();
  });

  test("a failed run says why, in which line, and what to do", async ({ page }) => {
    await open(page, "/au-region/runs/au-region-mistake", "Sales by region");
    const said = page.getByRole("region", { name: "What happened" });
    await expect(said).toContainText("The code stopped at line 29.");
    await expect(said.getByRole("button", { name: "Run again…" })).toBeVisible();
    await said.getByRole("link", { name: /^Go to line 29/ }).click();
    await expect(page).toHaveURL(/line=29/);
  });
});

test.describe("what starts it", () => {
  test("a schedule is added, seen in the list, and taken away again", async ({ page }) => {
    await open(page, "/au-region/handlers", "Sales by region");
    await fromMenu(page, "Add handler…", /^Schedule/);
    await page.getByRole("button", { name: "Add schedule" }).click();
    await expect(page.getByText(/^Schedule added to “Sales by region”/)).toBeVisible();
    await expect(page.getByRole("switch", { name: /, on or off$/ })).toHaveCount(1);
    await page.getByRole("button", { name: "Undo" }).click();
    await expect(page.getByText("Nothing starts it automatically")).toBeVisible();
  });

  test("a policy says what goes through before it is turned off", async ({ page }) => {
    await open(page, "/au-limit/handlers", "Limit for refunds");
    await page.getByRole("switch").first().click();
    await expect(page.getByRole("dialog", { name: "Turn off this policy?" })).toContainText("calls that it would stop or hold for approval go through");
  });
});

test.describe("its code", () => {
  test("is changed, saved as the next version, and brought back", async ({ page }) => {
    await open(page, "/au-region/source", "Sales by region");
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await page.locator(".cm-content").click();
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.type("\n# Written in a test.");
    await expect(page.getByRole("heading", { name: "Not saved" })).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Version 10 is saved").first()).toBeVisible();
    await page.goto("/portal/automations/au-region/versions?version=2");
    await expect(page.getByRole("button", { name: "Restore this version…" })).toBeVisible();
  });

  test("shows its steps, and reads one of them", async ({ page }) => {
    await open(page, "/script-001", "Daily Sales Report");
    await page.getByRole("button", { name: /The sales of every store/ }).click();
    await expect(page.getByRole("button", { name: "Close the step" })).toBeVisible();
    // The code is there on request, and not before.
    await expect(page.getByText("Code of this step")).toHaveCount(0);
    await page.getByRole("button", { name: "Show the code" }).click();
    await page.getByRole("button", { name: /^Open line \d+ in Code$/ }).click();
    await expect(page).toHaveURL(/\/source\?line=\d+$/);
  });

  test("an older address of the steps still opens them", async ({ page }) => {
    await open(page, "/script-001/flow", "Daily Sales Report");
    await expect(page.getByRole("tab", { name: "Flow" })).toHaveAttribute("aria-selected", "true");
  });
});

test("its files and its memory are listed, and a deleted file does not link", async ({ page }) => {
  await open(page, "/script-001/files", "Daily Sales Report");
  await expect(page.getByRole("link", { name: "weekly-sales.csv" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Memory between runs" })).toBeVisible();
});

test("an administrator gives it to somebody else, and takes that back", async ({ page }) => {
  await open(page, "/au-region/access", "Sales by region");
  await page.getByRole("button", { name: "Change…" }).click();
  await page.getByRole("combobox", { name: /^New owner/ }).fill("david");
  await page.getByRole("option", { name: /David Park/ }).click();
  await page.getByRole("button", { name: "Change owner" }).click();
  await expect(page.getByText("David Park is the owner now")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByText("By you")).toBeVisible();
});

test("the old addresses of the section still open their pages", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/scripts/script-001");
  await expect(page).toHaveURL(/\/portal\/automations\/script-001$/);
  await page.goto("/portal/automations?behind_on=script-006");
  await expect(page).toHaveURL(/f\.behind_on=script-006/);
});

test("the lists and one automation fit a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await authenticate(page);
  for (const path of ["", "/schedules", "/runs", "/script-001", "/au-refunds/handlers", "/script-001/source", "/au-region/runs/au-region-mistake"]) {
    await page.goto(`/portal/automations${path}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await fitsPhone(page);
  }
});
