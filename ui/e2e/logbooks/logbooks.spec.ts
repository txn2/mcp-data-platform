import { expect, test, type Locator } from "@playwright/test";
import { given, signIn } from "../signIn";

// What an entry on a work item says of itself (#3736): each logbook under its own
// name, every value under or after the name of its field, every total with the
// name of what it adds up. test/acceptance makes the entries and says what they
// hold in LOGBOOKS_HELD.

interface Held {
  /** What the logbook is called. */
  logbook: string;
  /** Each field of the entry and the value it shows. */
  values: Record<string, string>;
  /** What is added up, by the name of the field, null for nothing. */
  totals: Record<string, string> | null;
  note: string;
  /** Whether it has more fields than columns fit, so that they stand in one. */
  wide: boolean;
}

const WIDTHS = [1440, 1920, 390];
const PHONE = 390;

/** The cell of the only entry under a column of this name, once its entry is there. */
async function under(card: Locator, name: string): Promise<Locator> {
  await expect(card.getByRole("row")).not.toHaveCount(0);
  const heads = await card.getByRole("columnheader").allTextContents();
  expect(heads, `the columns have ${name}`).toContain(name);
  return card.getByRole("row").nth(1).getByRole("cell").nth(heads.indexOf(name));
}

for (const width of WIDTHS) {
  test(`each entry says what it records, at ${width}`, async ({ page }) => {
    const held = JSON.parse(given("LOGBOOKS_HELD")) as Held[];
    await page.setViewportSize({ width, height: 900 });
    await signIn(page);
    await page.goto(given("LOGBOOKS_ITEM"));
    for (const { logbook, values, totals, note, wide } of held) {
      const card = page.getByRole("region", { name: new RegExp(`^${logbook} `) });
      await expect(card, logbook).toHaveCount(1);
      await expect(card.getByRole("heading")).toContainText("1 entry");
      for (const [name, value] of Object.entries(values)) {
        if (width === PHONE || wide) await expect(card, `${logbook}: ${name}`).toContainText(`${name}: ${value}`);
        else await expect(await under(card, name), `${logbook}: ${name}`).toHaveText(value);
      }
      for (const [name, total] of Object.entries(totals ?? {})) await expect(card, `${logbook}: the total of ${name}`).toContainText(`${name} ${total}`);
      await expect(card.getByText(note)).toBeVisible();
      // Nothing in it is cut off at the side.
      expect(await card.evaluate((el) => el.scrollWidth - el.clientWidth), `${logbook}: what does not fit`).toBeLessThanOrEqual(0);
    }
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), "the page scrolls sideways").toBeLessThanOrEqual(0);
  });
}
