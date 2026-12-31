import { expect, test, type Page } from "@playwright/test";
import { given, signIn } from "../signIn";

// test/acceptance/issue_3715_test.go and issue_3747_test.go run these.
// SEARCH_WORD names one item of each kind that has a page.

const word = given("SEARCH_WORD");
const NOWHERE = "Page not found";

const results = (page: Page) => page.locator("main").getByRole("link", { name: new RegExp(word) });

/** opened fails unless the browser is at an item's page that is there. */
async function opened(page: Page, what: string): Promise<void> {
  await expect(page, what).toHaveURL(/^https?:\/\/[^/]+\/portal\/[a-z]/);
  expect(page.url(), what).not.toMatch(/portalhttp|\/portal\/.*https?:/);
  await expect(page.getByText(word).first(), what).toBeVisible();
  await expect(page.getByText(NOWHERE), what).toHaveCount(0);
}

// Each kind the search answers with that has a page, and where its pages are.
const KINDS: Record<string, RegExp> = {
  projects: /^\/portal\/projects\/[^/]+$/,
  work: /^\/portal\/projects\/[^/]+\/work\//,
  sites: /^\/portal\/sites\//,
  applications: /^\/portal\/applications\//,
  collections: /^\/portal\/collections\//,
  assets: /^\/portal\/assets\//,
  prompts: /^\/portal\/prompts\//,
  scripts: /^\/portal\/automations\//,
  knowledge_pages: /^\/portal\/knowledge\/pages\//,
  resources: /^\/portal\/resources\//,
};

test("a result of every kind opens its page", async ({ page }) => {
  await signIn(page);
  for (const [kind, at] of Object.entries(KINDS)) {
    await page.goto(`/portal/search?q=${word}&kind=${kind}`);
    const result = results(page).first();
    await expect(result, kind).toBeVisible();
    await result.click();
    await expect(page, kind).not.toHaveURL(/\/portal\/search/);
    expect(new URL(page.url()).pathname, kind).toMatch(at);
    await opened(page, kind);
  }
});

test("what is found while typing opens its page", async ({ page }) => {
  await signIn(page);
  await page.getByRole("combobox", { name: "Search everything" }).click();
  await page.keyboard.type(word, { delay: 20 });
  const found = page.getByRole("option", { name: new RegExp(`^(?!.*Search).*${word}`) }).first();
  await expect(found).toBeVisible();
  await found.click();
  await opened(page, "found while typing");
});

test("the search of a page that is not there opens its page", async ({ page }) => {
  await signIn(page);
  await page.goto("/portal/nothing-is-here");
  await expect(page.getByText(NOWHERE).first()).toBeVisible();
  await page.locator("main").getByRole("searchbox").or(page.locator("main input")).first().fill(word);
  const found = page.locator("main").getByRole("link", { name: new RegExp(word) }).or(page.getByRole("option", { name: new RegExp(word) })).first();
  await expect(found).toBeVisible();
  await found.click();
  await opened(page, "found on the page that is not there");
});

test("the search of Knowledge opens its page", async ({ page }) => {
  await signIn(page);
  await page.goto("/portal/knowledge");
  await page.locator("main input").first().fill(word);
  await expect(results(page).first()).toBeVisible();
  await results(page).first().click();
  await opened(page, "found in Knowledge");
});

test("the copied link of a project opens it", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await signIn(page);
  await page.goto(`/portal/search?q=${word}`);
  const project = page.locator("main li").filter({ has: page.locator('a[href*="/portal/projects/"]') }).filter({ hasText: "Project" }).last();
  await project.getByRole("button").click();
  await page.getByRole("menuitem", { name: "Copy link" }).click();
  const link = await page.evaluate(() => navigator.clipboard.readText());
  const other = await context.newPage();
  await signIn(other);
  await other.goto(link);
  await opened(other, link);
  await expect(other).toHaveURL(/\/portal\/projects\//);
});

// The peer was given a report, a pack of reports and, through their persona, a
// summary. A notification's link names the address the browser is at, which on
// a real platform is every notification's (#3747).
test("the notification of a share opens what was shared", async ({ page }) => {
  await signIn(page);
  for (const what of ["report", "pack", "summary"]) {
    const name = `${word} ${what}`;
    await page.goto("/portal/feedback#notifications");
    await page.getByRole("searchbox", { name: "Search notifications" }).fill(name);
    const notice = page.locator("main").getByRole("link", { name: new RegExp(name) });
    await expect(notice, what).toHaveCount(1);
    await expect(notice, "it opens here, not in a new tab").not.toHaveAttribute("target", "_blank");
    await notice.click();
    await expect(page, what).toHaveURL(what === "pack" ? /\/portal\/collections\/[^/]+$/ : /\/portal\/assets\/[^/]+$/);
    await expect(page.getByRole("heading", { name }).first(), what).toBeVisible();
    await expect(page.getByText(NOWHERE), what).toHaveCount(0);
  }
});
