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
const CANNOT = "You cannot open this page, or it no longer exists.";

const reading = (page: Page, title: string) => page.getByRole("heading", { level: 2, name: title, exact: true });
const list = (page: Page) => page.getByRole("navigation", { name: "Project pages" });
const trail = (page: Page) => page.getByRole("navigation", { name: "Pages opened" });

/** stillInside checks the project's header, tabs and page list are on screen. */
async function stillInside(page: Page): Promise<void> {
  await expect(page.getByRole("heading", { level: 1, name: f().projectName })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Knowledge" })).toBeVisible();
  await expect(list(page)).toBeVisible();
}

/** namesNothingClosed checks neither the name nor the id of what the reader cannot open is on the page. */
async function namesNothingClosed(page: Page): Promise<void> {
  const html = await page.locator("main").first().innerHTML();
  const x = f();
  for (const closed of [x.closedPageName, x.closedAssetName]) expect(html).not.toContain(closed);
  const text = await page.locator("main").first().innerText();
  for (const id of [x.closedPage, x.closedAsset]) expect(text).not.toContain(id);
}

async function openBrief(page: Page): Promise<void> {
  await page.goto(base());
  await expect(reading(page, "Brief")).toBeVisible();
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("references open two deep in the reading area, and Back returns one page at a time", async ({ page }) => {
  await openBrief(page);
  await page.getByRole("link", { name: "Positioning", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await stillInside(page);
  await expect(list(page).getByRole("button", { name: "Positioning", exact: true })).toHaveAttribute("aria-current", "page");
  await page.getByRole("link", { name: "Audience notes", exact: true }).click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await stillInside(page);
  await expect(trail(page)).toHaveText("Brief›Positioning›Audience notes");
  await expect(list(page).getByRole("button", { name: "Audience notes", exact: true })).toHaveAttribute("aria-current", "page");

  await page.getByRole("button", { name: "Back", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.goForward();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.goBack();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.goBack();
  await expect(reading(page, "Brief")).toBeVisible();
});

test("an asset, a resource and a portal address open in place, and another page comes back", async ({ page }) => {
  const x = f();
  await openBrief(page);
  for (const [link, title, full] of [
    [x.assetName, x.assetName, "Open in Assets"],
    [x.resourceName, x.resourceName, "Open in Resources"],
    ["how we talk", "Positioning", "Open in Knowledge"],
  ] as const) {
    await page.getByRole("link", { name: link, exact: true }).click();
    await expect(reading(page, title)).toBeVisible();
    await stillInside(page);
    await expect(page.getByRole("button", { name: full })).toBeVisible();
    await page.goBack();
    await expect(reading(page, "Brief")).toBeVisible();
  }
  await expect(page.getByRole("link", { name: "the vendor" })).toHaveAttribute("target", "_blank");

  // Any other portal page opens, and its own Back returns to the page being read.
  await page.getByRole("link", { name: "Positioning", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.getByRole("link", { name: "the site", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/sites/${x.site}`));
  await page.getByRole("button", { name: `Back to ${x.projectName}` }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(trail(page)).toHaveText("Brief›Positioning");
});

test("home is the page the reader started from, and a reload keeps the page and the trail", async ({ page }) => {
  await openBrief(page);
  await list(page).getByRole("button", { name: "Positioning", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await page.getByRole("link", { name: "Audience notes", exact: true }).click();
  await expect(trail(page)).toHaveText("Positioning›Audience notes");
  await page.reload();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await expect(trail(page)).toHaveText("Positioning›Audience notes");
  await trail(page).getByRole("button", { name: "Positioning" }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(trail(page)).toHaveCount(0);
});

test("the brief on the Overview opens the same way", async ({ page }) => {
  const x = f();
  await page.goto(`/portal/projects/${x.project}`);
  await expect(page.getByRole("link", { name: x.assetName, exact: true })).toBeVisible();
  await expect(page.locator("#brief-body")).not.toContainText(/mcp:|kp_/);
  await page.getByRole("link", { name: "Positioning", exact: true }).click();
  await expect(trail(page)).toHaveText("Brief›Positioning");
  await page.getByRole("link", { name: "Audience notes", exact: true }).click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.getByRole("button", { name: "Brief" }).first().click();
  await expect(page.getByRole("heading", { level: 2, name: "Brief", exact: true })).toBeVisible();
  await expect(trail(page)).toHaveCount(0);
});

test("references read as names, and what the reader cannot open has neither a name nor an id", async ({ page }) => {
  const x = f();
  await openBrief(page);
  for (const name of ["Positioning", x.assetName, x.resourceName]) await expect(page.getByRole("link", { name, exact: true })).toBeVisible();
  const article = page.locator("article");
  await expect(article.getByText("an item you cannot open")).toHaveCount(2);
  await expect(article).not.toContainText(/mcp:|kp_/);
  await namesNothingClosed(page);

  // The addresses themselves: in the trail, and as the page the tab opens on.
  for (const address of [`?open=knowledge_page:${x.closedPage}`, `?open=asset:${x.closedAsset}`]) {
    await page.goto(base() + address);
    await expect(page.getByText(CANNOT)).toBeVisible();
    await expect(trail(page)).toHaveText("Brief›An item you cannot open");
    await expect(page.getByRole("button", { name: /^Open in/ })).toHaveCount(0);
    await namesNothingClosed(page);
  }
  await page.goto(`${base()}/${x.closedPage}`);
  await expect(page.getByText(CANNOT)).toBeVisible();
  await namesNothingClosed(page);
});

test("the list nests pages, lists linked ones, searches and places a new page", async ({ page }) => {
  const x = f();
  await openBrief(page);
  const audience = list(page).getByRole("button", { name: "Audience notes", exact: true });
  await expect(list(page).getByRole("button").filter({ hasNotText: "Pages" }).first()).toHaveText("Brief");
  await expect(list(page).getByRole("listitem").filter({ has: page.getByRole("button", { name: "Positioning", exact: true }) }).getByRole("listitem")).toHaveText(["Audience notes"]);
  await page.getByRole("button", { name: "Collapse pages under Positioning" }).click();
  await expect(audience).toHaveCount(0);
  await page.getByRole("button", { name: "Open pages under Positioning" }).click();
  await expect(audience).toBeVisible();

  const linked = page.getByRole("region", { name: "Linked pages" });
  await expect(linked.getByRole("button")).toHaveText([x.linkedName]);
  await linked.getByRole("button", { name: x.linkedName }).click();
  await expect(reading(page, x.linkedName)).toBeVisible();
  await stillInside(page);

  const find = page.getByRole("searchbox", { name: "Find a page" });
  await find.fill("audience");
  await expect(list(page).getByRole("listitem")).toHaveText(["Audience notes"]);
  await find.fill("");

  await page.getByRole("button", { name: "New page" }).click();
  const dialog = page.getByRole("dialog", { name: "New page" });
  await dialog.getByLabel("Title").fill("Competitors");
  await dialog.getByLabel("Under").selectOption({ label: "Positioning" });
  await dialog.getByRole("button", { name: "Add page" }).click();
  await expect(page).toHaveURL(/\/knowledge\/[^/]+\/edit$/);
  await expect(list(page).getByRole("listitem").filter({ has: page.getByRole("button", { name: "Positioning", exact: true }) }).getByRole("listitem")).toHaveText(["Audience notes", "Competitors"]);
});

test("a Member edits a page reached through a link and returns to it", async ({ page }) => {
  await openBrief(page);
  await page.getByRole("link", { name: "Positioning", exact: true }).click();
  await page.getByRole("link", { name: "Audience notes", exact: true }).click();
  await expect(reading(page, "Audience notes")).toBeVisible();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("tab", { name: "Knowledge" })).toBeVisible();
  const title = page.getByLabel("Title", { exact: true });
  await expect(title).toHaveValue("Audience notes");
  await title.fill("Audience findings");
  await page.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(reading(page, "Audience findings")).toBeVisible();
  await expect(trail(page)).toHaveText("Brief›Positioning›Audience findings");
  await expect(list(page).getByRole("button", { name: "Audience findings", exact: true })).toHaveAttribute("aria-current", "page");
});

test("a Viewer is not offered Edit", async ({ page }) => {
  await openBrief(page);
  await page.getByRole("link", { name: "Positioning", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(page.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "New page" })).toHaveCount(0);
  await page.goto(`${page.url()}&edit=1`);
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(page.getByLabel("Title", { exact: true })).toHaveCount(0);
});

test("on a phone the list folds away and the page comes first", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await openBrief(page);
  await expect(list(page)).toBeHidden();
  const fold = page.getByRole("button", { name: /^Pages/ });
  await fold.click();
  await list(page).getByRole("button", { name: "Positioning", exact: true }).click();
  await expect(reading(page, "Positioning")).toBeVisible();
  await expect(list(page)).toBeHidden();
  await expect(fold).toContainText("Positioning");
  await fitsTheScreen(page);
});
