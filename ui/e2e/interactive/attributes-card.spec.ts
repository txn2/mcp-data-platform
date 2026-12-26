import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// The attributes of a thing stand in a narrow column on some pages. A value
// is read there in words, never letter below letter.

test("a value in the side column has the room of its words", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await authenticate(page);
  await page.goto("/portal/automations/script-001/overview");
  const card = page.getByTestId("attributes-card");
  await expect(card).toBeVisible();
  const narrow = await card.locator("dd:first-of-type > div > div").evaluateAll((all) => all.filter((e) => e.textContent!.length > 5 && e.getBoundingClientRect().width < 40).map((e) => e.textContent));
  expect(narrow).toEqual([]);
});
