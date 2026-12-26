import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/buttons");
});

test("a button that is off is reached by keyboard and says why", async ({ page }) => {
  const off = page.getByRole("button", { name: "Release to live" }).first();
  await off.focus();
  await expect(page.getByRole("tooltip")).toContainText("Nothing has changed since the last release.");
  await expect(off).toHaveAccessibleDescription("Nothing has changed since the last release.");
});

test("a finger on a button that is off shows why", async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 800 }, hasTouch: true, isMobile: true });
  const page = await context.newPage();
  await page.goto("/portal/gallery/buttons");
  await page.getByRole("button", { name: "Release to live" }).first().tap({ force: true }); // aria-disabled reads as disabled to Playwright
  await expect(page.getByRole("tooltip")).toContainText("Nothing has changed since the last release.");
  await context.close();
});

test("a running button keeps its width and cannot be pressed twice", async ({ page }) => {
  const run = page.locator('[data-specimen="Running and done"] button').first();
  const before = (await run.boundingBox())!.width;
  await run.click();
  await expect(run).toHaveAttribute("aria-busy", "true");
  await expect(run).toHaveAccessibleName("Releasing…");
  expect((await run.boundingBox())!.width).toBeGreaterThanOrEqual(before);
  await expect(run).toHaveAccessibleName("Released");
  await expect(run).toHaveAccessibleName("Release to live");
});

test("a menu works by keyboard, and an action that is off says why and does nothing", async ({ page }) => {
  const open = page.getByRole("button", { name: "More actions" });
  await open.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menuitem", { name: /^Edit/ })).toBeFocused();
  await page.keyboard.press("End");
  const last = page.getByRole("menuitem", { name: /Delete site/ });
  await expect(last).toBeFocused();
  await expect(last).toContainText("Wait until the release is done.");
  await page.keyboard.press("Enter");
  await expect(last).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(open).toBeFocused();
});

test("the split button remembers the target chosen in its menu", async ({ page }) => {
  await page.getByRole("button", { name: "Release somewhere else" }).click();
  await page.getByRole("menuitemradio", { name: /live/ }).click();
  await expect(page.getByRole("button", { name: "Release to live" }).last()).toBeVisible();
});

test("on a phone a menu is a sheet along the bottom", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.getByRole("button", { name: "More actions" }).click();
  const box = (await page.getByRole("menu").boundingBox())!;
  expect(box.x).toBe(0);
  expect(Math.round(box.width)).toBe(390);
  expect(Math.round(box.y + box.height)).toBe(800);
});

test("on a phone, letting go of the menu's button chooses nothing, and a press on an item does", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  const open = page.getByRole("button", { name: "More actions" });
  await open.scrollIntoViewIfNeeded();
  const box = (await open.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  // The case this is about: the sheet lies under the pointer.
  expect((await menu.boundingBox())!.y).toBeLessThan(box.y);
  await page.mouse.up();
  await expect(menu).toBeVisible();
  await page.getByRole("menuitem", { name: /Copy link/ }).click();
  await expect(menu).toBeHidden();
});
