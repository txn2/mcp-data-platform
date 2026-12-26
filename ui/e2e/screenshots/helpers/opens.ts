import type { Page } from "@playwright/test";

/** Presses buttons one after the other, each when it is there. */
export const pressing = (...names: (string | RegExp)[]) => async (page: Page) => {
  for (const name of names) await page.getByRole("button", { name, exact: true }).first().click();
};

/** Opens a window from a menu of the page. */
export const fromMenu = (menu: string | RegExp, item: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name: menu }).first().click();
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

/** Opens the facts of a page, which are folded where there is no room beside its parts. */
export async function unfold(page: Page): Promise<void> {
  const folded = page.locator("[data-folded]:not([open]) > summary");
  await page.getByRole("main").getByRole("heading").first().waitFor();
  if (await folded.count()) await folded.first().click();
}

/** Brings a part of a long page to the top of the picture. */
export const from = (text: string | RegExp) => async (page: Page) => {
  await page.getByText(text).first().evaluate((el) => el.scrollIntoView({ block: "start" }));
};
