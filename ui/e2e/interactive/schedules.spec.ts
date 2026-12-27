import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";
import { holdAnswers, noViolations } from "./helpers/answers";

// The timeline of the schedules with 135 of them (#3644 to #3646).

const PHONE = { width: 390, height: 844 };
const drawing = (page: Page) => page.getByRole("region", { name: "Timeline" });
const part = (page: Page, name: string) => page.getByRole("region", { name });
const names = (page: Page, name: string) => part(page, name).getByRole("listitem").locator("b").allTextContents();
const count = (page: Page) => page.getByRole("status").filter({ hasText: /schedules?$/ });

test.beforeEach(async ({ page }) => {
  // Half past five in the afternoon, so that a day has a past and a future.
  await page.clock.install({ time: new Date(2026, 11, 26, 17, 24) });
  await page.addInitScript(() => localStorage.setItem("mock-schedules", "many"));
});

async function open(page: Page, query = "") {
  await authenticate(page);
  await page.goto(`/portal/automations/schedules${query}`);
  await expect(drawing(page)).toBeVisible();
}

test.describe("the parts (#3646)", () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test("start with what runs at set times, by the first run, and each says how many failed", async ({ page }) => {
    await open(page);
    const headings = await drawing(page).getByRole("heading", { level: 3 }).allTextContents();
    expect(headings).toEqual([expect.stringMatching(/^At set times\d+ schedules1 with failed runs$/), "Every few hours3 schedules1 with failed runs", "Every few minutes38 schedules2 with failed runs"]);
    const set = await names(page, "At set times");
    expect(set).toContain("Load the supplier prices");
    expect(set.indexOf("Daily numbers of store 1")).toBeLessThan(set.indexOf("Load the supplier prices"));
    expect((await names(page, "Every few minutes")).slice(0, 2)).toEqual(["Copy new orders", "Watch the till queue"]);
    await expect(part(page, "At set times").getByRole("listitem").first()).toBeInViewport();
    await expect(part(page, "Every few minutes").getByText("Every 10 minutes, 144 a day").first()).toBeVisible();
    await noViolations(page);
  });

  test("draw a line for each run while they are 5 px apart, and else a bar with what failed", async ({ page }) => {
    await open(page);
    const row = (name: string) => part(page, "Every few minutes").getByRole("listitem").filter({ hasText: name });
    for (const [name, runs] of [["Update the stock levels", 144], ["Check the web shop", 96], ["Load the delivery notes", 48]] as const) {
      await expect(row(name).locator("[data-run]"), name).toHaveCount(runs);
      await expect(row(name).locator("[data-bar]")).toHaveCount(0);
    }
    await expect(row("Copy new orders").locator("[data-bar]")).toHaveCount(2);
    await expect(row("Copy new orders").locator("[data-run]")).toHaveCount(0);
    const failed = row("Watch the till queue").locator('[data-run="failed"]');
    await expect(failed).toHaveCount(2);
    await expect(failed.first()).toHaveAttribute("title", "9:15 AM: Failed");
    const lines = await row("Update the stock levels").locator("[data-run]").evaluateAll((all) => all.map((e) => e.getBoundingClientRect().left + e.getBoundingClientRect().width / 2));
    const gaps = lines.slice(1).map((x, i) => x - lines[i]!);
    expect(Math.min(...gaps)).toBeGreaterThanOrEqual(5);
  });

  test("stay folded while the filter and the day change, and show more by themselves", async ({ page }) => {
    await open(page);
    const often = part(page, "Every few minutes");
    await expect(often.getByRole("listitem")).toHaveCount(25);
    await often.getByRole("button", { name: "Show more schedules (13 left)" }).click();
    await expect(often.getByRole("listitem")).toHaveCount(38);
    await often.getByRole("button", { name: /^Every few minutes/ }).click();
    await expect(often.getByRole("listitem")).toHaveCount(0);
    await page.getByRole("button", { name: "The next day", exact: true }).click();
    await expect(page.getByRole("heading", { name: /Sunday, Dec 27/ })).toBeVisible();
    await expect(often.getByRole("button", { name: /^Every few minutes/ })).toHaveAttribute("aria-expanded", "false");
    await page.getByRole("searchbox", { name: "Search schedules" }).fill("supplier");
    await expect(count(page)).toHaveText(/of 135 schedules$/);
    await expect(often.getByRole("listitem")).toHaveCount(0);
    await expect(part(page, "At set times").getByRole("listitem")).toHaveCount(1);
  });

  test("keep the hours at the top of the page", async ({ page }) => {
    await open(page);
    const [main, hour] = [page.locator("main"), drawing(page).getByText("6 AM", { exact: true })];
    await main.evaluate((e) => e.scrollTo(0, 1500));
    await expect(hour).toBeInViewport();
    const top = await main.evaluate((e) => e.getBoundingClientRect().top);
    const pinned = await hour.evaluate((e) => e.closest(".sticky")!.getBoundingClientRect().top);
    expect(Math.abs(pinned - top)).toBeLessThan(1);
  });
});

for (const viewport of [{ width: 1440, height: 900 }, PHONE]) {
  test.describe(`the same minute, ${viewport.width} wide (#3645)`, () => {
    test.use({ viewport });

    test("nine are shown alone, until another day, a filter or Clear all", async ({ page }) => {
      await open(page);
      const only = page.getByRole("button", { name: "Show only these 9" });
      await expect(page.getByText("9 automations start at 10:00 PM, more than at any other time.")).toBeVisible();
      const set = part(page, "At set times");
      const before = await set.getByRole("listitem").first().textContent();
      await expect(count(page)).toHaveText("135 schedules");

      await only.click();
      await expect(page.getByText("Only the 9 automations that start at 10:00 PM.")).toBeVisible();
      await expect(page.getByText(/^Only the 9.*39 more also start then, because they run every few minutes or hours\. They are not shown\.$/)).toBeVisible();
      await expect(count(page)).toHaveText("9 of 135 schedules");
      expect(await names(page, "At set times")).toHaveLength(9);
      expect(await set.getByRole("listitem").first().textContent()).not.toBe(before);
      await expect(part(page, "Every few minutes")).toHaveCount(0);
      if (viewport !== PHONE) await expect(drawing(page).locator("[data-chosen-minute]")).toBeVisible();
      await noViolations(page);

      await page.getByRole("button", { name: "The next day", exact: true }).click();
      await expect(only).toBeVisible();
      await expect(count(page)).toHaveText("135 schedules");

      await only.click();
      await page.getByRole("searchbox", { name: "Search schedules" }).fill("s");
      await expect(count(page)).not.toHaveText(/^9 of/);
      await page.getByRole("button", { name: "Show only these 9" }).click();
      await expect(count(page)).toHaveText("9 of 135 schedules");
      await page.getByRole("button", { name: "Clear all" }).click();
      await expect(count(page)).toHaveText("135 schedules");
    });
  });
}

test("a week names the day of the busiest minute", async ({ page }) => {
  await open(page, "?time=week");
  await expect(page.getByText(/^9 automations started on Monday, Dec 21 at 10:00 PM, more than at any other time\.$/)).toBeVisible();
});

test.describe("on a phone", () => {
  test.use({ viewport: PHONE });

  test("has the parts in words, with the runs by time and what failed", async ({ page }) => {
    await open(page);
    await expect(part(page, "At set times").getByRole("button", { name: /^12:10 AM Load the supplier prices Failed$/ })).toBeVisible();
    await expect(part(page, "Every few minutes").getByRole("button", { name: /^Watch the till queue Every 5 minutes, 288 a day Failed: 9:15 AM and 9:20 AM\.$/ })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
    await noViolations(page);
  });
});

test.describe("while other rows are read (#3644)", () => {
  /** Holds what is asked next, presses, and looks at the page a moment later. */
  async function shows(page: Page, path: string, where: () => Promise<void>) {
    const answers = await holdAnswers(page, path);
    await where();
    await page.waitForTimeout(100);
    const now = await page.evaluate(() => ({ bar: document.querySelectorAll('[role="progressbar"][aria-label="Searching"]').length, pale: getComputedStyle(document.querySelector('[data-slot="drawing"]')!).opacity }));
    expect(now).toEqual({ bar: 1, pale: "0.45" });
    return answers;
  }
  const gone = async (page: Page) => {
    await expect(page.getByRole("progressbar", { name: "Searching" })).toHaveCount(0);
  };

  test("the timeline is pale under a bar, for a filter, a day and a range", async ({ page }) => {
    await open(page);
    for (const press of [/^The next day$/, "Week", "3 months", /^Paused/]) {
      const answers = await shows(page, "/schedules/timeline", () => page.getByRole("button", { name: press }).or(page.getByRole("radio", { name: press })).first().click());
      await expect(page.getByRole("status").filter({ hasText: "Searching…" })).toBeVisible();
      await answers.release();
      await gone(page);
      await expect(page.locator('[data-slot="drawing"]')).toHaveCSS("opacity", "1");
    }
  });

  test("the bar goes when the answer fails", async ({ page }) => {
    await open(page);
    const answers = await shows(page, "/schedules/timeline", () => page.getByRole("button", { name: "The next day", exact: true }).click());
    await answers.fail();
    await expect(page.getByText(/could not be loaded/).first()).toBeVisible({ timeout: 15000 });
    await gone(page);
  });

  test("reading again in the background shows nothing", async ({ page }) => {
    await open(page);
    const answers = await holdAnswers(page, "/schedules/timeline");
    // The timeline is read again once a minute.
    await page.clock.runFor(61_000);
    await answers.asked();
    await gone(page);
    await answers.release();
  });

  for (const [what, address, path, search] of [
    ["the tools by type", "/admin/tools?by=kind", "/tools", "Search by name, purpose or connection"],
    ["a board of assets", "/views/view-003", "/assets/list", "Search this view"],
  ] as const) {
    test(`${what} do the same`, async ({ page }) => {
      await authenticate(page);
      await page.goto(`/portal${address}`);
      const drawn = page.locator('[data-slot="drawing"]');
      await expect(drawn).toBeVisible();
      await expect(drawn).not.toBeEmpty();
      const answers = await shows(page, path, () => page.getByRole("searchbox", { name: search }).fill("sales"));
      await answers.release();
      await gone(page);
    });
  }
});
