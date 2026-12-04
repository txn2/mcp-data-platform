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
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("SITES_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
}

async function releasesTab(page: Page): Promise<void> {
  await page.goto(`/portal/sites/${env("SITES_SITE")}/releases`);
  await expect(page.getByTestId("release-7")).toBeVisible();
}

/** expectNoSidewaysScroll fails when the page, or the card holding the list, scrolls sideways. */
async function expectNoSidewaysScroll(page: Page): Promise<void> {
  const wide = await page.evaluate(() =>
    [document.documentElement, ...Array.from(document.querySelectorAll("main, [data-testid=release-list]"))]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.tagName.toLowerCase()}${el.getAttribute("data-testid") ? `[${el.getAttribute("data-testid")}]` : ""} ${el.scrollWidth}>${el.clientWidth}`),
  );
  expect(wide, "nothing scrolls sideways").toEqual([]);
}

/** lines is how many lines an element's text takes. */
async function lines(page: Page, testid: string, within: string): Promise<number> {
  return page.getByTestId(within).getByTestId(testid).evaluate((el) => {
    const lh = parseFloat(getComputedStyle(el).lineHeight);
    return Math.round(el.getBoundingClientRect().height / lh);
  });
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the list fits at desktop width, two lines a note, each row naming when and by whom", async ({ page }) => {
  await releasesTab(page);
  await expectNoSidewaysScroll(page);
  const card = await page.getByTestId("release-list").boundingBox();
  for (let n = 1; n <= 7; n++) {
    const row = page.getByTestId(`release-${n}`);
    const box = await row.boundingBox();
    expect(box!.x + box!.width, `release ${n} ends inside the card`).toBeLessThanOrEqual(card!.x + card!.width + 1);
    expect(await lines(page, "release-note", `release-${n}`), `release ${n}'s note`).toBeLessThanOrEqual(2);
    await expect(row.getByTestId("release-published")).toContainText("asset.owner@example.com");
  }
  await expect(page.getByTestId("release-5").getByTestId("release-changes-count")).toContainText("+1");
  await expect(page.getByTestId("release-1").getByTestId("release-removed")).toBeVisible();
});

test("a row opens from a click anywhere on it", async ({ page }) => {
  await releasesTab(page);
  await page.getByTestId("release-6").getByTestId("release-changes-count").click();
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${env("SITES_SITE")}/releases/6$`));
  await expect(page.getByTestId("release-byline")).toContainText("asset.owner@example.com");
});

test("a row opens from Enter", async ({ page }) => {
  await releasesTab(page);
  await page.getByTestId("release-4").focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${env("SITES_SITE")}/releases/4$`));
  await expect(page.getByTestId("release-moves")).toContainText("Published to dev");
});

test("a removed release's page shows its figures and history and nothing to do", async ({ page }) => {
  await page.goto(`/portal/sites/${env("SITES_SITE")}/releases/2`);
  await expect(page.getByTestId("release-removed")).toContainText("removed");
  await expect(page.getByTestId("figure-files")).toContainText("Files removed; counts kept");
  await expect(page.getByTestId("release-moves")).toContainText("Replaced in dev by release 3");
  await expect(page.getByText(/^All .* files$/)).toHaveCount(0);
  await expect(page.getByRole("button", { name: /Promote/ })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /^Open in/ })).toHaveCount(0);
  await expect(page.getByRole("combobox", { name: "Compare with" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "View change" })).toHaveCount(0);
});

test("nothing scrolls sideways at phone width, and every row's number, note and time show", async ({ browser }) => {
  const context = await browser.newContext({ viewport: PHONE, isMobile: true, hasTouch: true });
  const page = await context.newPage();
  await signInWithKey(page);
  await releasesTab(page);
  await expectNoSidewaysScroll(page);
  for (let n = 1; n <= 7; n++) {
    const row = page.getByTestId(`release-${n}`);
    await expect(row.getByText(String(n), { exact: true })).toBeVisible();
    await expect(row.getByTestId("release-note")).toBeVisible();
    await expect(row.getByTestId("release-published")).toBeVisible();
  }
  await context.close();
});
