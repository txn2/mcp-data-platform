import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The Change Log (#3447), as an administrator uses it: who changed what, what
// a text was before, and using an earlier one again.

const PHONE = { width: 390, height: 844 };
const sheet = (page: Page) => page.getByRole("dialog", { name: /^(Change|Setting|Connection|Persona)$/ });
const question = (page: Page) => page.getByRole("dialog", { name: /^Restore the .+\?$/ });
const link = (page: Page, name: string) => page.getByRole("main").getByRole("link", { name, exact: true }).first();

async function open(page: Page, search = "") {
  await authenticate(page);
  await page.goto(`/portal/admin/changelog${search}`);
  await expect(page.getByRole("heading", { name: "Change log", level: 1 })).toBeVisible();
}

test("the changes of one thing, and what a person did this week, are found", async ({ page }) => {
  // Wide enough for every filter to have its own button: at 1440 it depends on the system's fonts.
  await page.setViewportSize({ width: 1680, height: 900 });
  await open(page);
  await page.getByRole("searchbox", { name: "Search by name, person or text" }).fill("email");
  await expect(page.getByText(/^\d+ of 65 changes$/)).toBeVisible();
  await expect(link(page, "receipts-archive")).toHaveCount(0);
  await expect(link(page, "Email")).toBeVisible();
  await page.getByRole("searchbox", { name: "Search by name, person or text" }).fill("");
  await expect(page.getByText("65 changes", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Person", exact: true }).first().click();
  await page.getByRole("checkbox", { name: /Kevin Wilson/ }).check();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "When", exact: true }).first().click();
  await page.getByRole("radio", { name: /Last 7 days/ }).check();
  await expect(page).toHaveURL(/f\.by=kevin\.wilson%40example\.com&f\.at=7d|f\.at=7d&f\.by=kevin/);
  await expect(page.getByRole("button", { name: "Remove Person: Kevin Wilson" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Sarah Chen" })).toHaveCount(0);
});

test("a change opens and closes by keyboard, and the cursor is where the reader got to", async ({ page }) => {
  await open(page);
  await link(page, "Email").press("Enter");
  await expect(sheet(page)).toBeVisible();
  await page.keyboard.press("j");
  await page.keyboard.press("j");
  await expect(sheet(page).getByText("3 of 65")).toBeVisible();
  await expect(sheet(page).getByRole("heading", { name: "Store manager" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(sheet(page)).toHaveCount(0);
  await expect(link(page, "Store manager")).toBeFocused();
  await expect(page).toHaveURL(/changelog$/);
});

test("Back closes a change, and its link opens it again", async ({ page }) => {
  await open(page);
  await link(page, "Email").click();
  await expect(sheet(page).getByText("Password")).toBeVisible();
  const address = page.url();
  await page.goBack();
  await expect(sheet(page)).toHaveCount(0);
  await page.goto(address);
  await expect(sheet(page).getByText("Password")).toBeVisible();
});

test("the way through the changes goes on to the next page, which the list then shows", async ({ page }) => {
  await open(page);
  const last = page.getByRole("main").getByRole("table").getByRole("link").nth(49);
  await last.click();
  await expect(sheet(page).getByText("50 of 65")).toBeVisible();
  await page.keyboard.press("j");
  await expect(sheet(page).getByText("51 of 65")).toBeVisible();
  await expect(page).toHaveURL(/page=2/);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("main").getByRole("table").getByRole("link").first()).toBeFocused();
});

test("an earlier text is used again after a question that shows the difference, and is taken back", async ({ page }) => {
  await open(page);
  await link(page, "Agent instructions").click();
  await sheet(page).getByRole("button", { name: "Restore the previous text…" }).click();
  await expect(question(page).getByRole("button", { name: "Cancel" })).toBeFocused();
  await expect(question(page).getByRole("region", { name: "Changes to the current text" }).locator("del").first()).toBeVisible();
  // The question is answered first.
  const at = page.url();
  await page.keyboard.press("j");
  expect(page.url()).toBe(at);
  await question(page).getByRole("button", { name: "Restore text" }).click();
  await expect(page.getByText(/^The text of .+ was restored$/)).toBeVisible();
  await expect(sheet(page).getByText("1 of 66")).toBeVisible();
  await expect(sheet(page).getByText("This is the latest version and is in use.")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(sheet(page).getByText("2 of 67")).toBeVisible();
});

test("a text that was not saved is said in the question, which stays", async ({ page }) => {
  await open(page);
  await link(page, "Description").click();
  await sheet(page).getByRole("button", { name: "Restore the previous text…" }).click();
  await page.evaluate(() => {
    const real = window.fetch;
    window.fetch = (input, init) => (init?.method === "PUT" ? Promise.reject(new TypeError("Failed to fetch")) : real(input, init));
  });
  await question(page).getByRole("button", { name: "Restore text" }).click();
  await expect(question(page).getByText("Nothing was changed: the connection was lost.")).toBeVisible();
  await expect(question(page).getByRole("button", { name: "Try again" })).toBeFocused();
});

test("on a phone a row's menu narrows the list, and the cursor goes to what takes that off", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page);
  await page.getByRole("button", { name: "Actions for Store manager" }).first().click();
  await page.getByRole("menuitem", { name: "Show only changes of Store manager" }).click();
  await expect(page.getByRole("button", { name: "Remove Changed item: Store manager" })).toBeFocused();
  await page.getByRole("main").getByRole("link", { name: /Store manager/ }).first().click();
  await expect(sheet(page).getByText(/^1 of \d/)).toBeVisible();
  await sheet(page).getByRole("button", { name: "Close" }).last().click();
  await expect(sheet(page)).toHaveCount(0);
});
