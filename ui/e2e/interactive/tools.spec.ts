import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The tools (#3441 to #3444), as an administrator uses them: finding one,
// changing what assistants are told, and trying it.

const PHONE = { width: 390, height: 844 };

async function open(page: Page, path = "") {
  await authenticate(page);
  await page.goto(`/portal/admin/tools${path}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
}

const answer = (page: Page) => page.getByRole("region", { name: "Result" });

test("a tool is found and its description is rewritten and taken back", async ({ page }) => {
  await open(page);
  await page.getByRole("searchbox", { name: "Search by name, purpose or connection" }).or(page.getByLabel("Search by name, purpose or connection")).first().fill("browse");
  await page.getByRole("link", { name: /Browse the warehouse/ }).click();
  await page.getByRole("button", { name: "Edit" }).click();
  const field = page.getByRole("textbox", { name: /^Description/ });
  await expect(field).toBeFocused();
  await field.fill("Lists catalogs, schemas and tables.");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText(/^The description was saved/)).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByText("Lists catalogs, schemas and tables.")).toBeHidden();
});

// With motion: the question fades out, and the cursor then returns to the tab.
test.describe("leaving with a text that is not saved", () => {
  test.use({ reducedMotion: "no-preference" });

  for (const [how, leave] of [
    ["the mouse", (page: Page) => page.getByRole("tab", { name: "Activity" }).click()],
    ["the arrow keys", (page: Page) => page.getByRole("tab", { selected: true }).press("ArrowRight")],
  ] as const) {
    test(`asks once, by ${how}`, async ({ page }) => {
      await open(page, "/trino_browse");
      await page.getByRole("button", { name: "Edit" }).click();
      const text = page.getByRole("textbox", { name: /^Description/ });
      await text.fill("Half");
      await leave(page);
      await page.getByRole("dialog").getByRole("button", { name: "Keep editing" }).click();
      // The tab that was pressed has the cursor again, and asks nothing by itself.
      await expect(page.getByRole("tab", { selected: false }).and(page.locator(":focus"))).toBeVisible();
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await expect(text).toHaveValue("Half");
    });
  }
});

test("a query is written with a table from the catalog, and run by keyboard", async ({ page }) => {
  await open(page, "/trino_query/try");
  const sql = page.getByRole("textbox", { name: "SQL" });
  await sql.fill("SELECT * FROM");
  await page.getByRole("button", { name: "Insert table" }).press("Enter");
  await page.keyboard.type("stores");
  await page.getByRole("option").first().waitFor();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(sql).toHaveValue(/^SELECT \* FROM \w+\.\w+\.\w*store\w*$/);
  await expect(sql).toBeFocused();
  await page.getByRole("button", { name: "Run", exact: true }).press("Enter");
  await expect(answer(page).getByText("Successful")).toBeVisible();
  await expect(answer(page)).toBeFocused();
  await expect(answer(page).getByRole("table")).toBeVisible();
});

test("a tool that can change data asks, and says whose rights it has", async ({ page }) => {
  await open(page, "/shop__cancel_order/try");
  await page.getByRole("textbox", { name: "Order" }).fill("10482");
  await page.getByRole("combobox", { name: /^Run as/ }).click();
  await page.getByRole("option", { name: /Store Manager/ }).click();
  await expect(page.getByText("The tool runs with the permissions of Store Manager, not with yours.")).toBeVisible();
  await page.getByRole("button", { name: "Run…" }).click();
  await expect(page.getByRole("dialog")).toContainText("The tool runs with the permissions of Store Manager.");
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(answer(page)).toContainText("to see the result");
});

test("the values of one tab are there after a look at another", async ({ page }) => {
  await open(page, "/trino_query/try");
  await page.getByRole("textbox", { name: "SQL" }).fill("SELECT 1");
  await page.getByRole("tab", { name: "Activity" }).click();
  await expect(page.getByRole("heading", { name: "Recent calls" })).toBeVisible();
  await page.getByRole("tab", { name: "Try it" }).click();
  await expect(page.getByRole("textbox", { name: "SQL" })).toHaveValue("SELECT 1");
});

test("a dropped connection says that the tool may have run", async ({ page }) => {
  await open(page, "/crm__add_note/try");
  await page.getByRole("textbox", { name: "Account" }).fill("a1");
  await page.getByRole("textbox", { name: "Text" }).fill("crash");
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(answer(page).getByText("No response")).toBeVisible();
  await expect(answer(page)).toContainText("It is not known whether the tool ran.");
  await expect(page.getByRole("textbox", { name: "Text" })).toHaveValue("crash");
});

test("a query runs on a phone, and its answer is in view", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "/trino_query/try");
  await page.getByRole("textbox", { name: "SQL" }).fill("SELECT 1");
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(answer(page).getByText("Successful")).toBeInViewport();
});

test("an old address opens the same tool", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/admin/tools?selected=trino_query&tab=tryit");
  await expect(page).toHaveURL(/\/admin\/tools\/trino_query\/try$/);
  await expect(page.getByRole("heading", { name: "Run a query", level: 1 })).toBeVisible();
});
