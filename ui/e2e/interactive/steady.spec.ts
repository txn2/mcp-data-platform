import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Nothing moves by itself (#3620, #3621, #3625): the tabs of a section stay at
// their place while one after the other is opened and loads.

/** Notes the place of the page's first tabs at every frame until the page is left. */
async function watchTabs(page: Page) {
  await page.evaluate(() => {
    const seen = new Set<string>();
    Object.assign(window, { tabPlaces: seen });
    const look = () => {
      const tabs = document.querySelector('main [role="tablist"], main nav[aria-label]:has([aria-current="page"])');
      const at = tabs?.getBoundingClientRect();
      seen.add(at ? `${Math.round(at.left)},${Math.round(at.top)}` : "no tabs");
      requestAnimationFrame(look);
    };
    look();
  });
}

const places = (page: Page) => page.evaluate(() => [...(window as unknown as { tabPlaces: Set<string> }).tabPlaces]);

const SECTIONS = [
  { at: "/portal/knowledge/pages", tabs: ["Graph", "Catalog", "Insights", "Memory", "Changesets", "Pages"] },
  { at: "/portal/assets", tabs: ["Collections", "Assets"] },
  { at: "/portal/feedback", tabs: ["General", "Recent", "Notifications", "Waiting"] },
];

for (const { at, tabs } of SECTIONS) {
  test(`the tabs of ${at} stay in place while each one loads`, async ({ page }) => {
    await authenticate(page);
    await page.goto(at);
    const tab = (name: string) => page.locator("main").getByRole("tab", { name: new RegExp(`^${name}`) }).first();
    await expect(tab(tabs.at(-1)!)).toBeVisible();
    await page.waitForLoadState("networkidle");
    await watchTabs(page);
    for (const name of tabs) {
      await tab(name).click();
      await expect(tab(name)).toHaveAttribute("aria-selected", "true");
      await page.waitForLoadState("networkidle");
    }
    expect(await places(page)).toHaveLength(1);
  });
}

test("the Admin menu stays while the settings are opened", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/admin/settings");
  const menu = page.getByRole("complementary", { name: "Admin menu" });
  await expect(menu).toBeVisible();
  const before = await menu.boundingBox();
  await menu.getByRole("button", { name: "Users", exact: true }).click();
  await expect(page.locator("h1")).toHaveText("Users");
  await page.goBack();
  await expect(page.locator("h1")).toHaveText("Email");
  expect(await menu.boundingBox()).toEqual(before);
});
