import { test, expect, type Page } from "@playwright/test";
import { notAllowed } from "./helpers/exceptions";
import { measurePhoneFit } from "./helpers/phonefit";

/** Each look of the phone-width pass finds what it is for on a page made to
 * have it, and nothing once that is put right (#3268). */
const PRESS = "display:inline-block;width:44px;height:44px";
const cases = [
  { look: "smallTarget", bad: `<button style="width:30px;height:30px">x</button>`, good: `<button style="${PRESS}">x</button>` },
  { look: "smallTarget", bad: `<p><a href="#">Open</a></p>`, good: `<p>Read <a href="#">the guide</a> first.</p>` },
  { look: "smallTarget", bad: `<input type="checkbox">`, good: `<label style="${PRESS}"><input type="checkbox"></label>` },
  { look: "smallText", bad: `<p style="font-size:11px">Small</p>`, good: `<p style="font-size:12px">Small</p>` },
  { look: "table", bad: `<table><tr><td>1</td></tr></table>`, good: `<div data-grid><table><tr><td>1</td></tr></table></div>` },
  {
    look: "hiddenAction",
    bad: `<div style="overflow-x:auto"><table><tbody><tr><td><div style="width:900px">Name</div></td><td><button style="${PRESS}">x</button></td></tr></tbody></table></div>`,
    good: `<div style="overflow-x:auto"><table><tbody><tr><td><button style="${PRESS}">x</button></td><td><div style="width:900px">Name</div></td></tr></tbody></table></div>`,
  },
] as const;

const draw = (page: Page, body: string) =>
  page.setContent(`<!doctype html><meta name="viewport" content="width=device-width"><nav style="font-size:14px">Bar</nav><main style="font-size:14px">${body}</main>`);

test.use({ viewport: { width: 375, height: 812 } });

for (const [i, { look, bad, good }] of cases.entries()) {
  test(`${look} is found, and not once it is put right (${i + 1})`, async ({ page }) => {
    await draw(page, bad);
    const { found } = await measurePhoneFit(page);
    expect(found[look]).toHaveLength(1);
    expect(notAllowed("a page that is on no list", found).join()).toContain(look);
    await draw(page, good);
    expect((await measurePhoneFit(page)).found[look]).toEqual([]);
  });
}

test("a page wider than the screen is found, with what makes it so", async ({ page }) => {
  await draw(page, `<div style="width:600px">Wide</div>`);
  const fit = await measurePhoneFit(page);
  expect(fit.pageOverflow.length).toBeGreaterThan(0);
  expect(fit.offenders[0]?.text).toBe("Wide");
});

test("what only a phone is asked is not asked of a tablet", async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 812 });
  await draw(page, cases[0].bad + cases[4].bad + cases[3].bad);
  const { found } = await measurePhoneFit(page);
  expect([found.smallTarget, found.table, found.smallText.length]).toEqual([[], [], 1]);
});
