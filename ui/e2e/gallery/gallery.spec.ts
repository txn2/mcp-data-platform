import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

import { entries } from "../../src/gallery/entries";
import { measurePhoneFit } from "../screenshots/helpers/phonefit";

for (const entry of entries) {
  for (const colorScheme of ["light", "dark"] as const) {
    for (const width of [390, 1440]) {
      test(`${entry.id}, ${colorScheme}, ${width}`, async ({ browser }) => {
        const context = await browser.newContext({ colorScheme, viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        await page.goto(`/portal/gallery/${entry.id}`);
        await page.getByRole("heading", { name: entry.title, level: 2 }).waitFor();
        if (entry.id === "viewers") await page.getByTestId("vegalite-drawing").locator("svg").first().waitFor();

        const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect(wide, "the page scrolls sideways").toBeLessThanOrEqual(0);

        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([]);

        const { found } = await measurePhoneFit(page);
        expect(found.smallTarget, "smaller than a finger").toEqual([]);
        if (process.env["GALLERY_SHOTS"]) {
          await page.screenshot({ path: `${process.env["GALLERY_SHOTS"]}/${entry.id}-${colorScheme}-${width}.png`, fullPage: true });
        }
        await context.close();
      });
    }
  }
}
