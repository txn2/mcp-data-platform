import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Reading an asset or a file on a phone (#1693, #2390, #2601): one title, the
// thing itself, and everything about it in tabs under it.

const PHONE = { width: 390, height: 844 };

async function openOnPhone(page: Page, path: string) {
  // The sign-in helper waits for the navigation, which a phone does not show.
  await page.setViewportSize({ width: 1440, height: 900 });
  await authenticate(page);
  await page.setViewportSize(PHONE);
  await page.goto(path);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
}

async function expectNoSideScroll(page: Page) {
  const over = await page.evaluate(() => [document.documentElement, document.querySelector("main")!].map((el) => el.scrollWidth - el.clientWidth));
  expect(Math.max(...over)).toBeLessThanOrEqual(1);
}

for (const [what, path, tabs] of [
  ["a shared asset", "/portal/assets/ast-ext-001", ["Asset", "Details", "Data", "Links"]],
  ["a file", "/portal/resources/res-001", ["File", "Details", "Versions", "Used by"]],
] as const) {
  test(`${what} has its parts in tabs, and nothing goes past the edge`, async ({ page }) => {
    await openOnPhone(page, path);
    for (const name of tabs) {
      await page.getByRole("tab", { name: new RegExp(`^${name}`) }).click();
      await expectNoSideScroll(page);
    }
    const buttons = await page.getByTestId("page-header-actions").getByRole("button").evaluateAll((all) => all.map((b) => { const r = b.getBoundingClientRect(); return { left: r.left, right: r.right, height: r.height, width: r.width }; }));
    expect(buttons.length).toBeGreaterThan(0);
    for (const b of buttons) {
      expect(b.left).toBeGreaterThanOrEqual(0);
      expect(b.right).toBeLessThanOrEqual(PHONE.width);
      expect(Math.min(b.height, b.width)).toBeGreaterThanOrEqual(44);
    }
  });
}

test("a deck's buttons are in the menu", async ({ page }) => {
  await openOnPhone(page, "/portal/assets/ast-deck");
  await expect(page.locator("h1")).toHaveText("Q3 Regional Review");
  await expect(page.locator('iframe[title="HTML Preview"]')).toBeVisible();
  await page.getByRole("button", { name: "More for this asset" }).click();
  for (const name of ["Present", "All slides", "Export PDF", "Feedback", "Move to Trash…"]) await expect(page.getByRole("menuitem", { name, exact: true })).toBeVisible();
});

test("Full screen fills the screen, and Back closes it", async ({ page }) => {
  await openOnPhone(page, "/portal/assets/ast-deck");
  await page.getByRole("button", { name: "Full screen" }).click();
  await expect(page).toHaveURL(/[?&]view=full/);
  const frame = (await page.locator("iframe").first().boundingBox())!;
  expect(frame.width).toBeGreaterThan(PHONE.width - 24);
  expect(frame.height).toBeGreaterThan(PHONE.height - 80);
  await page.goBack();
  await expect(page).not.toHaveURL(/view=full/);
  await expect(page.getByRole("button", { name: "Full screen" })).toBeVisible();
});

test("a link to the full screen opens it, and Close goes to the page", async ({ page }) => {
  await openOnPhone(page, "/portal/assets/ast-deck?view=full");
  await page.getByRole("button", { name: "Close" }).click();
  await expect(page).toHaveURL(/\/portal\/assets\/ast-deck$/);
});
