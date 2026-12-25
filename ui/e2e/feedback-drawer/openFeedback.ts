import type { Page } from "@playwright/test";

/** openFeedback opens the feedback of the asset on show. On a phone it is a line of the asset's menu. */
export async function openFeedback(page: Page): Promise<void> {
  if (page.viewportSize()!.width >= 768) {
    await page.getByRole("main").getByRole("button", { name: /^Feedback( \d+)?$/ }).first().click();
    return;
  }
  await page.getByRole("button", { name: "More for this asset" }).click();
  await page.getByRole("menuitem", { name: /^Feedback/ }).click();
}
