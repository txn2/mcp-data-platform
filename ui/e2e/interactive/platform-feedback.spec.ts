import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Platform feedback (#3498 to #3501): what agents reported, what is done about
// it, and long texts that stay in their places (#2923).

async function open(page: Page, path = "") {
  await authenticate(page);
  await page.goto(`/portal/admin/platform-feedback${path}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
}

/** What scrolls sideways. */
const sideways = (page: Page) =>
  page.evaluate(() =>
    [document.documentElement, document.body, ...Array.from(document.querySelectorAll("main"))]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.tagName} ${el.scrollWidth}>${el.clientWidth}`),
  );

test("a post is read, planned and taken back, by keyboard", async ({ page }) => {
  await open(page);
  await page.getByRole("link", { name: /^Export the sales of all 212 stores/ }).press("Enter");
  await expect(page.getByRole("heading", { name: "Blocked on trino_export", level: 1 })).toBeVisible();
  await page.getByRole("button", { name: "Decide" }).press("Enter");
  await page.keyboard.press("Enter");
  await expect(page.getByText(/^Decided by you/)).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).press("Enter");
  await expect(page.getByText(/^Nobody has decided yet/)).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("heading", { name: "Platform feedback", level: 1 })).toBeVisible();
});

test("several posts are declined with one reason", async ({ page }) => {
  await open(page);
  await page.getByRole("checkbox", { name: /^Select Find out which columns/ }).click();
  await page.getByRole("checkbox", { name: /^Select Look at a picture/ }).click();
  await page.getByRole("button", { name: "Decline…" }).click();
  const sheet = page.getByRole("dialog", { name: "Decline 2 posts" });
  await sheet.getByRole("button", { name: "Decline" }).click();
  await expect(sheet.getByRole("textbox", { name: /Reason/ })).toBeFocused();
  await page.keyboard.type("The catalog says this.");
  await sheet.getByRole("button", { name: "Decline" }).click();
  await expect(page.getByText("2 posts are declined")).toBeVisible();
  await expect(page.getByRole("link", { name: /^Look at a picture/ })).toHaveCount(0);
});

test("a message that did not arrive is found and sent again", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "Show them" }).click();
  await page.getByRole("link", { name: /^Send the weekly report/ }).click();
  await page.getByRole("button", { name: "Send again to platform-team" }).click();
  await expect(page.getByText("Waiting to be sent")).toBeVisible();
});

test("a post becomes a task", async ({ page }) => {
  await open(page, "/pfb_blocked_6");
  await page.getByRole("button", { name: "Make a task…" }).click();
  const sheet = page.getByRole("dialog", { name: "New task" });
  await sheet.getByRole("combobox", { name: /Project/ }).click();
  await page.getByRole("option").first().click();
  await sheet.getByRole("button", { name: "Create task" }).click();
  await expect(sheet).toBeHidden();
  await expect(page.getByRole("heading", { name: "Task" })).toBeVisible();
  await expect(page.getByRole("link", { name: /Find out which columns/ })).toBeVisible();
});

for (const width of [390, 768, 1280, 1920]) {
  test(`long posts stay in their places at ${width}px`, async ({ page }) => {
    await open(page);
    await page.setViewportSize({ width, height: 900 });
    await expect(page.getByRole("link", { name: /^Compare the totals/ })).toBeVisible();
    expect(await sideways(page)).toEqual([]);
    await page.getByRole("link", { name: /^Compare the totals/ }).click();
    await page.getByRole("button", { name: "Show all of it: What stopped it" }).click();
    expect(await sideways(page)).toEqual([]);
  });
}
