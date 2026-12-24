import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

import { entries } from "../../src/gallery/entries";

for (const entry of entries) {
  for (const colorScheme of ["light", "dark"] as const) {
    for (const width of [390, 1440]) {
      test(`${entry.id}, ${colorScheme}, ${width}`, async ({ browser }) => {
        const context = await browser.newContext({ colorScheme, viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        await page.goto(`/portal/gallery/${entry.id}`);
        await page.getByRole("heading", { name: entry.title }).waitFor();

        const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect(wide, "the page scrolls sideways").toBeLessThanOrEqual(0);

        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([]);

        if (width === 390) {
          const small = await page.evaluate(() =>
            // Radix keeps a native select behind its own, out of reach and out of sight.
            [...document.querySelectorAll("[data-specimen] :is(button,input,select,textarea,[role=combobox],[role=switch],[role=tab]):not([aria-hidden=true])")]
              .map((el) => ({ el, box: (el.closest("label") ?? el).getBoundingClientRect() }))
              .filter(({ box }) => box.width > 0 && (box.height < 43.5 || box.width < 43.5))
              .map(({ el, box }) => `${el.getAttribute("aria-label") ?? el.textContent} ${Math.round(box.width)}x${Math.round(box.height)}`),
          );
          expect(small, "smaller than a finger").toEqual([]);
        }
        if (process.env["GALLERY_SHOTS"]) {
          await page.screenshot({ path: `${process.env["GALLERY_SHOTS"]}/${entry.id}-${colorScheme}-${width}.png`, fullPage: true });
        }
        await context.close();
      });
    }
  }
}
