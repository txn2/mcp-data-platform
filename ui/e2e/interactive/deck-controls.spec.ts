import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// The page of a slide deck (#1769). The deck's own buttons share the row over
// the document, and the document fills the window: both are what a browser does
// with the layout, so both are asked of a drawn page.

const SIZES = [{ width: 1440, height: 900 }, { width: 1920, height: 1080 }];

const content = (page: Page) => page.getByRole("region", { name: "Content" });

async function openDeck(page: Page) {
  await authenticate(page);
  await page.goto("/portal/assets/ast-deck");
  await expect(content(page).locator("iframe")).toBeVisible();
}

for (const size of SIZES) {
  test.describe(`at ${size.width}x${size.height}`, () => {
    test.use({ viewport: size });

    test("the deck's buttons share one row over the document", async ({ page }) => {
      await openDeck(page);
      const row = page.getByTestId("content-controls");
      const boxes = [];
      for (const button of [row.getByRole("button", { name: "Present" }), row.getByRole("button", { name: "Export PDF" }), content(page).getByRole("button", { name: "Edit the HTML" }), content(page).getByRole("button", { name: "Full screen" })]) {
        await expect(button).toBeVisible();
        boxes.push((await button.boundingBox())!);
      }
      const middles = boxes.map((b) => Math.round(b.y + b.height / 2));
      expect(Math.max(...middles) - Math.min(...middles)).toBeLessThanOrEqual(2);
      // Going from slide to slide belongs to the deck, so it stands with it.
      const slides = page.getByRole("group", { name: "Slides" });
      for (const name of ["Previous slide", "Next slide", "All slides"]) await expect(slides.getByRole("button", { name })).toBeVisible();
    });

    test("the document fills the window, and the page does not scroll", async ({ page }) => {
      await openDeck(page);
      const frame = (await content(page).locator("iframe").boundingBox())!;
      expect(frame.y + frame.height).toBeLessThanOrEqual(size.height);
      expect(frame.height).toBeGreaterThan(size.height * 0.5);
      expect(await page.locator("main").evaluate((m) => m.scrollHeight - m.clientHeight)).toBeLessThanOrEqual(1);
    });
  });
}
