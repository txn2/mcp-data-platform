import { readdirSync } from "node:fs";
import path from "node:path";

import { expect, test } from "@playwright/test";

import { states } from "./states";

// Every state approved as a mockup, compared with the picture that was approved.
const WIDTHS = [1440, 390];

// A picture nothing is compared with would be approved and never held.
test("every approved picture has its state", () => {
  const wanted = states.flatMap((s) => WIDTHS.map((width) => `${s.ticket}-${s.name}-${width}.png`));
  expect(readdirSync(path.join(import.meta.dirname, "pictures")).sort()).toEqual(wanted.sort());
});

for (const s of states) {
  for (const width of WIDTHS) {
    test(`#${s.ticket} ${s.name} at ${width}`, async ({ page }) => {
      await page.setViewportSize({ width, height: width < 768 ? (s.tall ?? s.height ?? 844) : (s.height ?? 900) });
      await page.clock.setFixedTime(new Date("2026-12-09T15:00:00"));
      await page.addInitScript((kept) => { for (const [key, value] of Object.entries(kept)) localStorage.setItem(key, value); }, s.kept ?? {});
      await page.goto(s.path);
      await expect(page.getByText(s.shows).filter({ visible: true }).first()).toBeVisible({ timeout: 20_000 });
      await expect(page.locator("main [data-slot=skeleton]")).toHaveCount(0);
      await s.then?.(page);
      // A picture that did not load holds still too.
      await expect.poll(() => page.locator("main img").evaluateAll((all) => (all as HTMLImageElement[]).filter((i) => i.offsetParent && !(i.complete && i.naturalWidth > 0)).map((i) => i.alt || i.src))).toEqual([]);
      const part = s.part?.(page);
      await part?.scrollIntoViewIfNeeded();
      await expect(part ?? page).toHaveScreenshot(`${s.ticket}-${s.name}-${width}.png`, { animations: "disabled", caret: "hide" });
    });
  }
}
