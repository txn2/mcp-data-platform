import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The names of the columns stop at the top edge of what scrolls (#3635): a
// row that passes above them is seen as cut off.

const SIZES = [[390, "light"], [768, "dark"], [1440, "light"], [1440, "dark"], [1920, "light"], [1920, "dark"], [390, "dark"], [768, "light"]] as const;

/** Its eight rows are answered with 200, as a file has whose table scrolls. */
const LONG_FILE = "/assets/ast-008";

/** Every place that draws a table whose headings stay in view. */
const TABLES: [what: string, address: string, before?: (page: Page) => Promise<void>][] = [
  ["a list", "/assets?sort=name"],
  ["a list in groups of days", "/assets"],
  ["the data table of a file", LONG_FILE],
  ["the table of the graph", "/knowledge/graph", async (page) => { await page.getByRole("button", { name: "Table", exact: true }).or(page.getByRole("radio", { name: "Table", exact: true })).first().click(); }],
  ["possible duplicates", "/duplicates"],
];

/**
 * Scrolls the first of the tables until its headings have to stay, and answers
 * how far they are from the edge of the box that scrolls, and what is above.
 */
const pinned = (page: Page) => page.evaluate(() => {
  const table = document.querySelector('[data-slot="table-container"][data-scrolls="false"]')!;
  const head = table.querySelector<HTMLElement>('[data-slot="table-head"]')!;
  let box = table.parentElement!;
  while (!(/auto|scroll/.test(getComputedStyle(box).overflowY) && box.scrollHeight > box.clientHeight) && box.parentElement) box = box.parentElement;
  // Of a page that scrolls around the box, the part with the box.
  box.scrollIntoView({ block: "nearest" });
  const edge = () => box.getBoundingClientRect().top + box.clientTop;
  // Past the headings and half a row, so that a row lies under them.
  box.scrollTop += table.getBoundingClientRect().top - edge() + 20;
  const [h, t] = [head.getBoundingClientRect(), table.getBoundingClientRect()];
  const above = document.elementFromPoint(h.left + h.width / 2, edge() + 2);
  return { needed: t.top < edge() - 5, off: Math.abs(h.top - edge()), covered: head.contains(above) || head === above, box: box.tagName };
});

for (const [what, address, before] of TABLES) {
  test(`${what}: the headings stop at the top edge`, async ({ page }) => {
    // It loads the page once for each of SIZES, 16 seconds in all on a machine that does nothing else.
    test.slow();
    await authenticate(page);
    await page.addInitScript((address) => {
      const real = window.fetch;
      const long = ["Region,Quarter,Revenue", ...Array.from({ length: 200 }, (_, i) => `West ${i},Q1,${i * 1000}`)].join("\n");
      window.fetch = (input, init) => (String(input instanceof Request ? input.url : input).includes(`${address}/content`) ? Promise.resolve(new Response(long, { headers: { "Content-Type": "text/csv" } })) : real(input, init));
    }, LONG_FILE);
    let checked = 0;
    for (const [width, colorScheme] of SIZES) {
      // Low, so that a short table has to scroll too.
      await page.setViewportSize({ width, height: 420 });
      await page.emulateMedia({ colorScheme });
      await page.goto(`/portal${address}`);
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await before?.(page);
      const table = page.locator('[data-slot="table-container"][data-scrolls="false"]').first();
      // A phone has rows in place of some tables.
      if (width < 768 && !(await table.waitFor({ timeout: 3000 }).then(() => true, () => false))) continue;
      await expect(table.locator('[data-slot="table-row"]').nth(2)).toBeAttached();
      expect(await pinned(page), `${width} ${colorScheme}`).toEqual({ needed: true, off: expect.closeTo(0, 0), covered: true, box: expect.any(String) });
      checked += 1;
    }
    expect(checked).toBeGreaterThanOrEqual(6);
  });
}
