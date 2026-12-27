import { expect, test, type Page } from "@playwright/test";
import { PHONE, env, fitsTheScreen, signInWithKey } from "./session";

// #3048: a project's knowledge is read inside the project.
// test/acceptance/issue_3048_test.go makes the project and runs each case as
// the person it names.
//
// The project's Brief refers to Positioning (a page of the project, as a
// reference and as a portal address), to an asset and a resource, to a site,
// and to a page and an asset the reader cannot open. Positioning refers to
// Audience notes, which sits under it. KNOWLEDGE holds their names and ids.

interface Fixture {
  project: string;
  projectName: string;
  positioning: string;
  audience: string;
  asset: string;
  assetName: string;
  resourceName: string;
  site: string;
  linkedName: string;
  closedPage: string;
  closedPageName: string;
  closedAsset: string;
  closedAssetName: string;
}

const f = (): Fixture => JSON.parse(env("KNOWLEDGE")) as Fixture;
const base = () => `/portal/projects/${f().project}/knowledge`;
const NOT_FOR_YOU = "You do not have access to this item";
const HERE = "Page not found";

const reading = (page: Page, title: string) => page.getByRole("heading", { level: 2, name: title, exact: true });
const side = (page: Page) => page.getByRole("region", { name: "All pages" });
const pages = (page: Page) => side(page).getByRole("treegrid", { name: "Pages" });
const inTree = (page: Page, title: string) => pages(page).getByRole("button", { name: title, exact: true });
const text = (page: Page) => page.getByRole("region", { name: /^(Page|Opened items)$/ });
const link = (page: Page, name: string) => text(page).getByRole("link", { name, exact: true });
const back = (page: Page, to: string) => page.getByRole("button", { name: `Back to ${to}`, exact: true });

/** stillInside checks the project's header, tabs and page list are on screen. */
async function stillInside(page: Page): Promise<void> {
  await expect(page.getByRole("heading", { level: 1, name: f().projectName })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Knowledge" })).toBeVisible();
  await expect(side(page)).toBeVisible();
}

/** opened checks what was opened, in order, after where the reader started. */
async function opened(page: Page, names: string[]): Promise<void> {
  await page.getByRole("button", { name: /opened items$/ }).click();
  await expect(page.getByRole("menuitem")).toContainText(names);
  await page.keyboard.press("Escape");
}

/** namesNothingClosed checks neither the name nor the id of what the reader cannot open is on the page. */
async function namesNothingClosed(page: Page): Promise<void> {
  const html = await page.locator("main").first().innerHTML();
  const x = f();
  for (const closed of [x.closedPageName, x.closedAssetName]) expect(html).not.toContain(closed);
  const words = await page.locator("main").first().innerText();
  for (const id of [x.closedPage, x.closedAsset]) expect(words).not.toContain(id);
}

async function openBrief(page: Page): Promise<void> {
  await page.goto(base());
  await expect(reading(page, "About the launch")).toBeVisible();
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("references open two deep in the reading area, and Back returns one page at a time", async ({ page }) => {
  await openBrief(page);
  await link(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await stillInside(page);
  await expect(inTree(page, "Positioning")).toHaveAttribute("aria-current", "page");
  await link(page, "Audience notes").click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await stillInside(page);
  await opened(page, ["About the launch", "Positioning", "Audience notes"]);
  await expect(inTree(page, "Audience notes")).toHaveAttribute("aria-current", "page");

  await back(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.goForward();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.goBack();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.goBack();
  await expect(reading(page, "About the launch")).toBeVisible();
});

test("an asset, a resource and a portal address open in place, and another page comes back", async ({ page }) => {
  const x = f();
  await openBrief(page);
  for (const [name, title, kept] of [
    [x.assetName, x.assetName, "Open in Assets"],
    [x.resourceName, x.resourceName, "Open in Resources"],
    ["how we talk", "Positioning", null],
  ] as const) {
    await link(page, name).click();
    await expect(reading(page, title)).toBeVisible();
    await stillInside(page);
    // A page of this project is kept here, so there is nowhere else to open it.
    if (kept) await expect(page.getByRole("button", { name: kept })).toBeVisible();
    else await expect(page.getByRole("button", { name: /^Open in/ })).toHaveCount(0);
    await page.goBack();
    await expect(reading(page, "About the launch")).toBeVisible();
  }
  await expect(text(page).getByRole("link", { name: "the vendor" })).toHaveAttribute("target", "_blank");

  // Any other portal page opens, and the browser's Back returns to the page being read.
  await link(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await link(page, "the site").click();
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${x.site}`));
  await page.goBack();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(back(page, "About the launch")).toBeVisible();
});

test("home is the page the reader started from, and a reload keeps the page and the trail", async ({ page }) => {
  await openBrief(page);
  await inTree(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await link(page, "Audience notes").click();
  await expect(back(page, "Positioning")).toBeVisible();
  await page.reload();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await back(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(page.getByRole("button", { name: /^Back to/ })).toHaveCount(0);
});

test("the brief on the Overview opens the same way", async ({ page }) => {
  const x = f();
  await page.goto(`/portal/projects/${x.project}`);
  const brief = page.getByRole("region", { name: "About this project" });
  await expect(brief.getByRole("link", { name: x.assetName, exact: true })).toBeVisible();
  await expect(brief).not.toContainText(/mcp:|kp_/);
  await brief.getByRole("link", { name: "Positioning", exact: true }).click();
  await expect(back(page, "Overview")).toBeVisible();
  await link(page, "Audience notes").click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.getByRole("button", { name: /opened items$/ }).click();
  await page.getByRole("menuitem", { name: /^Overview/ }).click();
  await expect(brief).toBeVisible();
  await expect(page.getByRole("button", { name: /^Back to/ })).toHaveCount(0);
});

test("references read as names, and what the reader cannot open has neither a name nor an id", async ({ page }) => {
  const x = f();
  await openBrief(page);
  for (const name of ["Positioning", x.assetName, x.resourceName]) await expect(link(page, name)).toBeVisible();
  await expect(text(page).getByText("an item without access")).toHaveCount(2);
  await expect(text(page)).not.toContainText(/mcp:|kp_/);
  await namesNothingClosed(page);

  // The addresses themselves: opened from a page, and as the page the tab opens on.
  for (const address of [`?open=knowledge_page:${x.closedPage}`, `?open=asset:${x.closedAsset}`]) {
    await page.goto(base() + address);
    await expect(reading(page, NOT_FOR_YOU)).toBeAttached();
    await expect(back(page, "About the launch")).toBeVisible();
    await expect(page.getByRole("button", { name: /^Open in/ })).toHaveCount(0);
    await namesNothingClosed(page);
  }
  await page.goto(`${base()}/${x.closedPage}`);
  await expect(reading(page, HERE)).toBeVisible();
  await namesNothingClosed(page);
});

test("the list nests pages, lists linked ones, searches and places a new page", async ({ page }) => {
  const x = f();
  await openBrief(page);
  const row = (title: string) => pages(page).getByRole("row").filter({ has: page.getByRole("button", { name: title, exact: true }) });
  await expect(pages(page).getByRole("row").first()).toContainText("About the launch");
  await expect(row("Audience notes")).toHaveAttribute("aria-level", "2");
  await inTree(page, "Positioning").focus();
  await page.keyboard.press("ArrowLeft");
  await expect(row("Audience notes")).toHaveCount(0);
  await page.keyboard.press("ArrowRight");
  await expect(row("Audience notes")).toBeVisible();

  const linked = page.getByRole("region", { name: "Pages from Knowledge" });
  await expect(linked.getByRole("listitem")).toHaveCount(1);
  await linked.getByRole("button", { name: x.linkedName, exact: true }).click();
  await expect(reading(page, x.linkedName)).toBeVisible();
  await stillInside(page);
  await namesNothingClosed(page);

  await row("Positioning").getByRole("button", { name: "More actions for Positioning" }).click();
  await page.getByRole("menuitem", { name: "Add sub-page" }).click();
  const dialog = page.getByRole("dialog", { name: "New page" });
  await dialog.getByRole("textbox", { name: "Title" }).fill("Competitors");
  await dialog.getByRole("button", { name: "Create page" }).click();
  await expect(page).toHaveURL(/\/knowledge\/[^/?]+\?edit=1$/);
  await expect(row("Competitors")).toHaveAttribute("aria-level", "2");

  await openBrief(page);
  // Five pages are seen as a whole; the search comes with the sixth.
  await expect(page.getByRole("searchbox", { name: "Search pages" })).toHaveCount(0);
  await page.getByRole("button", { name: "Add page", exact: true }).click();
  await dialog.getByRole("textbox", { name: "Title" }).fill("Prices");
  await dialog.getByRole("button", { name: "Create page" }).click();
  await expect(row("Prices")).toHaveAttribute("aria-level", "1");
  await openBrief(page);
  await page.getByRole("searchbox", { name: "Search pages" }).fill("told us");
  // What is found takes the place of the list of pages.
  await expect(side(page).getByRole("button", { name: /Competitors/ })).toHaveCount(0);
  await expect(side(page).getByRole("button", { name: /Audience notes/ })).toBeVisible();
});

test("a Member edits a page reached through a link and returns to it", async ({ page }) => {
  await openBrief(page);
  await link(page, "Positioning").click();
  await link(page, "Audience notes").click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("tab", { name: "Knowledge" })).toBeVisible();
  const title = page.getByRole("textbox", { name: "Title" });
  await expect(title).toHaveValue("Audience notes");
  await title.fill("Audience findings");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(reading(page, "Audience findings")).toBeVisible();
  await expect(back(page, "Positioning")).toBeVisible();
  await expect(inTree(page, "Audience findings")).toHaveAttribute("aria-current", "page");
});

test("a Viewer is not offered Edit", async ({ page }) => {
  await openBrief(page);
  await link(page, "Positioning").click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(page.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^(More actions for Positioning|Add page$)/ })).toHaveCount(0);
  await page.goto(`${page.url()}&edit=1`);
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Title" })).toHaveCount(0);
});

test("on a phone the list folds away and the page comes first", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await openBrief(page);
  await expect(side(page)).toHaveCount(0);
  await page.getByRole("button", { name: /^All pages/ }).click();
  await side(page).getByRole("button", { name: /^Positioning/ }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(side(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^All pages/ })).toBeVisible();
  await fitsTheScreen(page);
});
