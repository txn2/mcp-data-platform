import { test, expect, type Page } from "@playwright/test";

// #2837: the Resources page over a library of 50,000 folders and 100,000
// files stays responsive. test/acceptance/issue_2837_test.go seeds it as one
// folder of the Global library, SCALE_CASE.top, holding a folder per day, one
// day (SCALE_CASE.day) holding 5,000 message folders of two files each.
const env = (name: string): string => {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance (issue_2837)`);
  return v;
};

/** The longest one interaction may take to answer. */
const INTERACTION_MS = 1000;

async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const nav = page.locator("nav");
  const apiKey = page.getByLabel("Access key", { exact: true });
  const which = await Promise.race([
    nav.waitFor({ state: "visible", timeout: 60_000 }).then(() => "nav" as const),
    apiKey.waitFor({ state: "visible", timeout: 60_000 }).then(() => "login" as const),
  ]);
  if (which === "login") {
    await apiKey.fill(env("SCALE_API_KEY"));
    await page.getByRole("button", { name: "Sign in with the key" }).click();
    await nav.waitFor({ state: "visible", timeout: 60_000 });
  }
}

/**
 * Resolves on the first animation frame cond holds in the page. An interaction
 * is timed to the frame it answered on rather than through expect's retries,
 * which re-check at 100, 250 and 500 ms and so added their own wait to what
 * was measured: one interaction read 1,149 ms on #2857's pre-merge nightly.
 */
async function frameWhen<A>(page: Page, cond: (arg: A) => boolean, arg: A): Promise<void> {
  await page.waitForFunction(cond, arg, { polling: "raf", timeout: INTERACTION_MS * 10 });
}

/** How long fn takes to make done true. */
async function timed(page: Page, what: string, fn: () => Promise<void>, done: () => Promise<void>): Promise<number> {
  const start = Date.now();
  await fn();
  await done();
  const took = Date.now() - start;
  console.log(`${what}: ${took} ms`);
  return took;
}

/** Whether something of the page is drawn, by a selector. */
const drawn = (page: Page, selector: string) =>
  frameWhen(page, (s) => (document.querySelector(s)?.getBoundingClientRect().height ?? 0) > 0, selector);

test("a large library loads, opens a folder of 5,000 folders, and turns its pages", async ({ page }) => {
  const c = JSON.parse(env("SCALE_CASE")) as { top: string; day: string };
  await signIn(page);
  const folders = page.getByRole("navigation", { name: "Folders" });
  const list = page.getByRole("table");

  // The page opens on the folder holding every day.
  const load = await timed(
    page,
    "load the folder of 301 days",
    () => page.goto(`/portal/resources/lib/global/${c.top}`).then(() => undefined),
    () => expect(list.getByRole("link", { name: c.day })).toBeVisible(),
  );
  // The load includes the portal's own scripts; the folder's answer is the part
  // this ticket is about, timed by the interactions below.
  expect(load).toBeLessThan(10_000);

  // The folders beside the list: the folder of days, then the day holding 5,000.
  const days = await timed(
    page,
    "show the 301 days beside the list",
    () => folders.getByRole("button", { name: `Show the folders in ${c.top}` }).click(),
    () => drawn(page, `nav[aria-label="Folders"] [aria-label="Show the folders in ${c.day}"]`),
  );
  expect(days).toBeLessThan(INTERACTION_MS);
  const open = await timed(
    page,
    "show the day's 5,000 folders beside the list",
    () => folders.getByRole("button", { name: `Show the folders in ${c.day}` }).click(),
    () => drawn(page, `nav[aria-label="Folders"] a[href*="/${c.day}/"]`),
  );
  expect(open).toBeLessThan(INTERACTION_MS);
  await expect(folders.getByText(/^And 4,?940 more in the list$/)).toBeVisible();

  const show = await timed(
    page,
    "list the day's 5,000 folders",
    () => folders.getByRole("link", { name: c.day, exact: true }).click(),
    () => drawn(page, `[data-row] a[href*="/${c.day}/"]`),
  );
  expect(show).toBeLessThan(INTERACTION_MS);

  // One page of them is drawn at a time, and each page answers as fast.
  const rows = list.locator("[data-row]");
  await expect(rows).toHaveCount(50);
  const pages = page.getByRole("navigation", { name: /^Pages of / });
  await expect(pages).toContainText("of 5,000");
  for (let i = 2; i <= 6; i++) {
    const before = (await rows.first().getAttribute("data-row"))!;
    const took = await timed(
      page,
      `page ${i}`,
      () => pages.getByRole("button", { name: "Next page" }).click(),
      () => frameWhen(page, (was) => { const now = document.querySelector("[data-row]")?.getAttribute("data-row"); return Boolean(now) && now !== was; }, before),
    );
    expect(took).toBeLessThan(INTERACTION_MS);
    await expect(rows).toHaveCount(50);
  }
});
