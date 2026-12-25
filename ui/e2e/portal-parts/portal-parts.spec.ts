import { expect, test, type Page } from "@playwright/test";
import { portalNavItems } from "../../src/components/layout/nav/navItems";

// #3579: the frame around every page and the parts most pages use, on a running
// platform. test/acceptance/issue_3579_test.go runs each case as the person it
// names and checks the result through the platform.
//
// PARTS_BASE_URL is the portal's origin and PARTS_API_KEY the key of the person
// the case is run as. PARTS_ASSET is the asset, PARTS_NAME its name,
// PARTS_PROJECT a project's name and PARTS_WORDS the words to type.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3579_test.go`);
  return v;
}

const keyBox = (page: Page) => page.getByLabel("Access key", { exact: true });
const bar = (page: Page) => page.getByRole("navigation", { name: "Sections" });
/** The page's name. A page being left is hidden, not gone, until the next one's code arrives. */
const heading = (page: Page) => page.getByRole("heading", { level: 1 });
/** The item itself among what the search box offers, beside the line that opens all results. */
const offered = (page: Page) => page.getByRole("option", { name: new RegExp(`^${env("PARTS_NAME")}`) }).first();
const said = (page: Page) => page.locator("[data-slot=toast]");

async function signIn(page: Page, at = "/portal/"): Promise<void> {
  await page.goto(`${at}?login=api_key`);
  await keyBox(page).fill(env("PARTS_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(keyBox(page)).toHaveCount(0);
}

const openAsset = (page: Page) => page.goto(`/portal/assets/${env("PARTS_ASSET")}`);

/** Chooses a line of the asset's own menu. */
async function choose(page: Page, line: string): Promise<void> {
  await page.getByRole("button", { name: "More for this asset" }).click();
  await page.getByRole("menuitem", { name: line, exact: true }).click();
}

test("a refused key stays to be put right, and a good one signs in", async ({ page }) => {
  await page.goto("/portal/?login=api_key");
  await keyBox(page).fill("not-a-key");
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(keyBox(page)).toHaveAttribute("aria-invalid", "true");
  await expect(keyBox(page)).toHaveValue("not-a-key");
  await keyBox(page).fill(env("PARTS_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(heading(page)).toHaveText("Home");
});

test("every section opens from All sections under its own name", async ({ page }) => {
  test.setTimeout(180_000);
  await signIn(page);
  for (const s of portalNavItems) {
    await bar(page).getByRole("button", { name: /^More/ }).click();
    const panel = page.getByRole("dialog", { name: "All sections" });
    await panel.getByRole("button", { name: s.label }).filter({ hasText: s.purpose }).click();
    await expect(panel).toHaveCount(0);
    await expect(heading(page).filter({ hasText: s.label })).toHaveCount(1);
  }
});

test("search finds an item by its name and opens it with the keyboard", async ({ page }) => {
  await signIn(page);
  await page.keyboard.press("ControlOrMeta+k");
  await page.keyboard.type(env("PARTS_NAME"));
  await expect(offered(page)).toBeVisible();
  // The first line is marked as soon as something is typed, ready for Enter.
  await expect(offered(page)).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("PARTS_ASSET")}`));
});

test("an address that is not there says so and leads on", async ({ page }) => {
  await signIn(page);
  await page.goto("/portal/nothing-is-here");
  await expect(heading(page)).toHaveCount(1);
  await expect(page.locator("main")).toContainText(/not/i);
  await page.locator("main").getByRole("button", { name: /Home/ }).or(page.locator("main").getByRole("link", { name: /Home/ })).first().click();
  await expect(heading(page)).toHaveText("Home");
});

test("somebody without access asks for it", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  await expect(heading(page)).toContainText(/You cannot open .* yet/);
  await page.getByLabel(/^Why do you need access\?/).fill(env("PARTS_WORDS"));
  await page.getByRole("button", { name: "Ask for access" }).click();
  await expect(page.getByText(`You wrote: “${env("PARTS_WORDS")}”`)).toBeVisible();
});

test("the owner lets them open it from the share dialog", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  await page.getByRole("button", { name: "Share", exact: true }).first().click();
  const dialog = page.getByRole("dialog", { name: /^Share/ });
  await expect(dialog.getByText(env("PARTS_WORDS"))).toBeVisible();
  await dialog.getByRole("button", { name: "Let them open it" }).click();
  await expect(said(page)).toContainText("can open it now, and was told");
  await expect(dialog.getByText(env("PARTS_WORDS"))).toHaveCount(0);
});

test("the person who asked opens it", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  await expect(heading(page)).toContainText(env("PARTS_NAME"));
});

test("an item is added to a project", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  await choose(page, "Add to a project…");
  const dialog = page.getByRole("dialog", { name: "Add to project" });
  await dialog.getByRole("searchbox").fill(env("PARTS_PROJECT"));
  await dialog.getByText(env("PARTS_PROJECT")).first().click();
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(said(page)).toContainText(env("PARTS_PROJECT"));
});

test("a document is changed in the editor and an earlier version is made current", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  await page.getByRole("region", { name: "Content" }).getByRole("button", { name: "Edit the text" }).click();
  const box = page.getByRole("textbox").filter({ hasText: "First words" });
  await box.click();
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.type(`\n\n${env("PARTS_WORDS")}`);
  await page.getByRole("textbox", { name: "Describe the change" }).fill("Added a line");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(said(page)).toContainText("Saved as a new version");

  await page.reload();
  await page.getByRole("button", { name: "Details", exact: true }).click();
  await page.getByRole("tab", { name: /^Versions/ }).click();
  await page.getByRole("button", { name: "What changed in version 2" }).click();
  await expect(page.getByTestId("version-compare-lines")).toContainText(env("PARTS_WORDS"));
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "More for version 1" }).click();
  await page.getByRole("menuitem", { name: /^Go back to this version/ }).click();
  await page.getByRole("dialog", { name: "Go back to version 1?" }).getByRole("button", { name: "Go back" }).click();
  await expect(said(page)).toContainText("Version 1 is current again");
});

test("deleting asks first, and Cancel keeps the item", async ({ page }) => {
  await signIn(page);
  await openAsset(page);
  const question = page.getByRole("dialog", { name: /^Move .* to Trash\?$/ });
  await choose(page, "Move to Trash…");
  await expect(question).toContainText("You can restore it from Trash for 30 days.");
  await question.getByRole("button", { name: "Keep it" }).click();
  await expect(question).toHaveCount(0);
  await expect(heading(page)).toContainText(env("PARTS_NAME"));
  await choose(page, "Move to Trash…");
  await question.getByRole("button", { name: "Move to Trash" }).click();
  await expect(page.getByText(`${env("PARTS_NAME")}” is in Trash`)).toBeVisible();
});

test("a phone has the bar below, search and no sideways scrolling", async ({ browser }) => {
  const context = await browser.newContext({ baseURL: env("PARTS_BASE_URL"), viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  const page = await context.newPage();
  await signIn(page);
  await expect(bar(page).getByRole("button")).toHaveCount(5);
  for (const b of await bar(page).getByRole("button").all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await openAsset(page);
  await expect(page.getByRole("button", { name: "Share", exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
  await bar(page).getByRole("button", { name: /^Search/ }).tap();
  const field = page.getByRole("combobox", { name: "Search everything" });
  await field.fill(env("PARTS_NAME"));
  await offered(page).tap();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("PARTS_ASSET")}`));
  await context.close();
});
