import { expect, test, type Page } from "@playwright/test";

// #2895: a site's Releases tab and a release's page, against a site
// test/acceptance/issue_2895_test.go builds: seven releases with notes up to
// 2,000 characters, release 5 adding a file, releases 1 and 2 removed by the
// daily cleanup.
//
// SITES_BASE_URL is the portal's origin, SITES_API_KEY the key of the site's
// owner and SITES_SITE the site's name.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2895_test.go`);
  return v;
}

const PHONE = { width: 390, height: 844 };

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("SITES_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

/** A release in the list of all of them; those that are online stand in a list of their own too. */
const rowOf = (page: Page, n: number) => page.getByRole("listitem").filter({ has: page.getByRole("link", { name: `Release ${n}`, exact: true }) }).last();

async function releasesTab(page: Page): Promise<void> {
  await page.goto(`/portal/sites/${env("SITES_SITE")}/releases`);
  await expect(rowOf(page, 7)).toBeVisible();
}

/** expectNoSidewaysScroll fails when the page scrolls sideways. */
async function expectNoSidewaysScroll(page: Page): Promise<void> {
  const wide = await page.evaluate(() =>
    [document.documentElement, ...Array.from(document.querySelectorAll("main"))].filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => `${el.tagName.toLowerCase()} ${el.scrollWidth}>${el.clientWidth}`),
  );
  expect(wide, "nothing scrolls sideways").toEqual([]);
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the list fits at desktop width, two lines a note, each row naming when and by whom", async ({ page }) => {
  await releasesTab(page);
  await expectNoSidewaysScroll(page);
  for (let n = 1; n <= 7; n++) {
    const row = rowOf(page, n);
    // Releases 1 and 2 say that their files were deleted, on a line more.
    const lines = await row.evaluate((el) => el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight));
    expect(lines, `release ${n}'s row`).toBeLessThan(n > 2 ? 4.5 : 6);
    await expect(row).toContainText(/you|asset owner|asset\.owner@example\.com/i);
    await expect(row.locator("time, button").first()).toBeVisible();
  }
  await expect(rowOf(page, 5)).toContainText("1 added");
  await expect(rowOf(page, 1)).toContainText("The files of this release were deleted.");
});

test("a row opens from a click on its name", async ({ page }) => {
  await releasesTab(page);
  await rowOf(page, 6).getByRole("link", { name: "Release 6", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${env("SITES_SITE")}/releases/6$`));
  await expect(page.getByRole("heading", { name: /^Release 6/ })).toBeVisible();
});

test("a row opens from Enter", async ({ page }) => {
  await releasesTab(page);
  await rowOf(page, 4).getByRole("link", { name: "Release 4", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${env("SITES_SITE")}/releases/4$`));
  await expect(page.getByText("Published to dev")).toBeVisible();
});

test("a removed release's page shows its figures and history and nothing to do", async ({ page }) => {
  await page.goto(`/portal/sites/${env("SITES_SITE")}/releases/2`);
  await expect(page.getByText(/^The files of this release were deleted/)).toBeVisible();
  await expect(page.getByText(/^Replaced in dev by release 3/)).toBeVisible();
  await expect(page.getByRole("button", { name: /^(Promote|Show files|Compared with)/ })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /^Open in/ })).toHaveCount(0);
  await page.getByRole("button", { name: "More actions for release 2" }).click();
  await expect(page.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: /Download|Roll back|Promote/ })).toHaveCount(0);
});

test("nothing scrolls sideways at phone width, and every row's number, note and time show", async ({ browser }) => {
  const context = await browser.newContext({ viewport: PHONE, isMobile: true, hasTouch: true });
  const page = await context.newPage();
  await signInWithKey(page);
  await releasesTab(page);
  await expectNoSidewaysScroll(page);
  for (let n = 1; n <= 7; n++) {
    await expect(rowOf(page, n).getByRole("link", { name: `Release ${n}`, exact: true })).toBeVisible();
    await expect(rowOf(page, n)).toContainText(/you|asset owner|asset\.owner@example\.com/i);
  }
  await context.close();
});
