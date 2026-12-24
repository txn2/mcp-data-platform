import { expect, test, type Page } from "@playwright/test";

const live = (page: Page) => page.locator('[data-specimen="A page with both files"]');
/** The card of the page, not one of those that stand still in a window. */
const card = (page: Page) => page.locator('body > [data-slot="download-card"]');

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/download");
  await expect(live(page)).toBeVisible();
});

test("the card says how far it is and what came of it, and stays until it is closed", async ({ page }) => {
  const button = live(page).getByRole("button", { name: "Download", exact: true });
  await button.click();
  await expect(card(page)).toContainText("Preparing the file…");
  await expect(live(page).getByRole("button", { name: "Downloading…" })).toBeDisabled();
  await expect(card(page).getByRole("progressbar")).toHaveAttribute("aria-valuenow", /[2-8]0/);
  await expect(card(page)).toContainText("4.2 MB. It opens in any browser, without the internet.");
  // Nobody was on the card, so the cursor is left where it was.
  await expect(button).toBeFocused();
  await page.waitForTimeout(6500);
  await card(page).getByRole("button", { name: "Close" }).click();
  await expect(card(page)).toHaveCount(0);
  await expect(button).toBeFocused();
});

test("Cancel stops it and gives the cursor back", async ({ page }) => {
  await live(page).getByRole("button", { name: "Download", exact: true }).click();
  await card(page).getByRole("button", { name: "Cancel" }).click();
  await expect(card(page)).toHaveCount(0);
  await expect(page.getByText("Download canceled")).toBeVisible();
  await expect(live(page).getByRole("button", { name: "Download", exact: true })).toBeFocused();
});

test("the arrow offers the original file", async ({ page }) => {
  await live(page).getByRole("button", { name: "Choose what to download" }).click();
  await page.getByRole("menuitem", { name: /^Original file/ }).click();
  await expect(card(page)).toContainText("This is the original file. Its pictures and data may need the internet.");
});

test("a failure keeps its Try again, and offers the original unless there is no connection", async ({ page }) => {
  await live(page).getByRole("button", { name: "Server error" }).click();
  await expect(card(page)).toContainText("The download did not finish");
  await expect(card(page).getByRole("button", { name: "Get the original file" })).toBeVisible();
  await card(page).getByRole("button", { name: "Close" }).click();
  await live(page).getByRole("button", { name: "No connection" }).click();
  await expect(card(page).getByRole("button", { name: "Try again" })).toBeVisible();
  await expect(card(page).getByRole("button", { name: "Get the original file" })).toHaveCount(0);
});

test("the cursor stays on the card while it changes, and missing parts are listed when asked for", async ({ page }) => {
  await live(page).getByRole("button", { name: "Parts missing" }).click();
  await card(page).getByRole("button", { name: "Cancel" }).focus();
  await expect(card(page)).toContainText("50 parts or more could not be put in the file.");
  await expect(card(page).getByRole("button", { name: "Close" })).toBeFocused();
  await expect(card(page).getByRole("listitem")).toHaveCount(0);
  await card(page).getByRole("button", { name: "See what is missing" }).click();
  await expect(card(page).getByRole("list", { name: "Missing parts" })).toBeFocused();
});

test("too many downloads count down", async ({ page }) => {
  await live(page).getByRole("button", { name: "Too many" }).click();
  await expect(card(page).getByRole("button", { name: "Try again" })).toBeDisabled();
  await expect(card(page)).toContainText("You can try again now.", { timeout: 8000 });
  await expect(card(page).getByRole("button", { name: "Try again" })).toBeEnabled();
});

test("on a phone the card is above the bar and inside the screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await live(page).getByRole("button", { name: "Saved" }).click();
  await expect(card(page)).toContainText("Downloaded");
  const box = (await card(page).boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  expect(box.y + box.height).toBeLessThanOrEqual(844 - 56);
});
