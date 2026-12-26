import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Home (#3305), as a person starts the day with it: what waits, and the way
// back to what they had open.

const part = (page: Page, name: string) => page.getByRole("region", { name });

async function open(page: Page) {
  await authenticate(page);
  await page.goto("/portal/");
  await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
}

test("a request that waits opens where it is answered, by keyboard", async ({ page }) => {
  await open(page);
  await part(page, "Waiting for you").getByRole("link", { name: /wants to change it/ }).press("Enter");
  await expect(page).toHaveURL(/\/feedback\?open=access_request-ar-1#waiting$/);
  await expect(page.getByRole("heading", { level: 2, name: "Q4 Revenue Dashboard" }).first()).toBeFocused();
  await page.goBack();
  await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
});

test("the rest of what waits is in the Inbox", async ({ page }) => {
  await open(page);
  await part(page, "Waiting for you").getByRole("link", { name: /more in your Inbox$/ }).click();
  await expect(page.getByRole("tab", { name: /^Waiting for you/, selected: true })).toBeVisible();
});

test("one part that fails leaves the others", async ({ page }) => {
  await page.addInitScript(() => {
    const real = window.fetch;
    let failing = 0;
    window.fetch = (...args) => (String(args[0]).includes("/portal/favorites") && failing++ < 2 ? Promise.resolve(new Response("{}", { status: 500 })) : real(...args));
  });
  await open(page);
  const favorites = part(page, "Favorites");
  await expect(favorites.getByRole("button", { name: "Try again" })).toBeVisible({ timeout: 20_000 });
  await expect(part(page, "Waiting for you").getByRole("listitem")).toHaveCount(5);
  await favorites.getByRole("button", { name: "Try again" }).click();
  await expect(favorites.getByRole("link").first()).toBeVisible();
});

test("it fits a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page);
  await expect(part(page, "Waiting for you").getByRole("listitem")).toHaveCount(5);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
