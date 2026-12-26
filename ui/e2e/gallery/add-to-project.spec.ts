import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/add-to-project");
  await page.getByRole("heading", { name: "Add to project" }).waitFor();
});

const said = (page: Page) => page.locator("[data-slot=toast]");
const dialog = (page: Page) => page.getByRole("dialog", { name: "Add to project" });
const all = (page: Page) => dialog(page).getByRole("group", { name: "All projects" });
const tick = (page: Page, name: string) => all(page).getByRole("checkbox", { name, exact: true });

async function open(page: Page, name: string) {
  await page.getByRole("button", { name, exact: true }).click();
  await expect(dialog(page)).toBeVisible();
}

test("nothing changes until the button is pressed, and then it can be undone", async ({ page }) => {
  await open(page, "Already in two");
  await expect(dialog(page).getByRole("searchbox", { name: "Search projects" })).toBeFocused();
  await tick(page, "Mobile app").uncheck();
  await tick(page, "Platform").check();
  await expect(page.getByRole("status").filter({ hasText: "Saving" })).toHaveCount(0);
  await dialog(page).getByRole("button", { name: "Add to 1, remove from 1" }).click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(said(page)).toContainText("Added to Platform, removed from Mobile app");
  await said(page).getByRole("button", { name: "Undo" }).click();
  await expect(said(page)).toContainText("Changes undone");
});

test("one that is refused keeps its tick and its reason, and trying again does only that", async ({ page }) => {
  await open(page, "In no project yet");
  await tick(page, "Storefront").check();
  await tick(page, "Archived a moment ago").check();
  await dialog(page).getByRole("button", { name: "Add to 2 projects" }).click();
  await expect(dialog(page)).toContainText("1 change was saved. One change failed. See the reason below its name.");
  await expect(all(page).getByRole("alert")).toHaveText("It could not be added. This project was archived; its lead can bring it back.");
  await expect(tick(page, "Archived a moment ago")).toBeChecked();
  const posts: string[] = [];
  page.on("request", (r) => { if (r.method() === "POST") posts.push(r.url()); });
  await dialog(page).getByRole("button", { name: "Try again" }).click();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts[0]).toContain("/projects/gp-refused/links");
});

test("saving can be stopped, and what was not reached stays asked for", async ({ page }) => {
  await open(page, "In no project yet");
  for (const name of ["Mobile app", "Platform", "Storefront", "Loyalty program"]) await tick(page, name).check();
  await dialog(page).getByRole("button", { name: "Add to 4 projects" }).click();
  await expect(dialog(page)).toContainText("Saving 1 of 4");
  await expect(tick(page, "Mobile app")).toBeDisabled();
  await dialog(page).getByRole("button", { name: "Stop" }).click();
  await expect(dialog(page)).toContainText(/Stopped\. \d changes? (was|were) saved before that\. The remaining projects were not changed\./);
  await expect(tick(page, "Loyalty program")).toBeChecked();
});

test("some of several items in a project is a dash, and ticking adds the others", async ({ page }) => {
  await open(page, "12 assets, some in it");
  const portal = tick(page, "Customer Portal");
  await expect(portal).toHaveJSProperty("indeterminate", true);
  await expect(portal).toHaveAccessibleDescription("5 of 12 already added");
  const posts: string[] = [];
  page.on("request", (r) => { if (r.method() === "POST") posts.push(r.url()); });
  await portal.check();
  await dialog(page).getByRole("button", { name: "Add", exact: true }).click();
  await expect(said(page)).toContainText("Added to Customer Portal", { timeout: 15_000 });
  expect(posts).toHaveLength(7);
});

test("a project you only view is shown and cannot be cleared", async ({ page }) => {
  await open(page, "In one you only view");
  await expect(tick(page, "Finance reporting")).toBeDisabled();
  await expect(tick(page, "Finance reporting")).toHaveAccessibleDescription(/Only the project team can remove it/);
});

test("a search shows where a match stands, and Escape empties it before it closes", async ({ page }) => {
  await open(page, "In no project yet");
  await dialog(page).getByRole("searchbox").fill("short");
  await expect(dialog(page).getByRole("checkbox")).toHaveCount(1);
  await expect(dialog(page).getByRole("checkbox", { name: "Short links" })).toHaveAccessibleDescription("In Storefront / Customer Portal");
  await page.keyboard.press("Escape");
  await expect(dialog(page).getByRole("searchbox")).toHaveValue("");
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "In no project yet" })).toBeFocused();
});

test("no match offers a new project, which is then ticked", async ({ page }) => {
  await open(page, "In no project yet");
  await dialog(page).getByRole("searchbox").fill("Storefront 2");
  await dialog(page).getByRole("button", { name: "Create “Storefront 2”" }).click();
  const making = page.getByRole("dialog", { name: "New project" });
  await expect(making.getByRole("textbox", { name: "Name" })).toHaveValue("Storefront 2");
  await making.getByRole("textbox", { name: "Name" }).fill("storefront");
  await making.getByRole("button", { name: "Create and select" }).click();
  await expect(making.getByRole("alert")).toContainText("A project named storefront already exists here. Choose another name or another parent project.");
  await making.getByRole("radio", { name: "Platform" }).check();
  await making.getByRole("button", { name: "Create and select" }).click();
  await expect(tick(page, "storefront")).toBeChecked();
  await expect(tick(page, "storefront")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("alertdialog", { name: "Close without saving?" })).toContainText("The new project storefront is kept.");
});

test("a list that is not loaded says nothing changed, and no project offers one", async ({ page }) => {
  await open(page, "Not loaded");
  await expect(dialog(page)).toContainText("Your projects could not be loaded");
  await expect(dialog(page).getByRole("button", { name: "Try again" })).toBeVisible();
  await page.keyboard.press("Escape");
  await open(page, "No project at all");
  await expect(dialog(page)).toContainText("No projects yet");
  await expect(dialog(page).getByRole("button", { name: "Create a project" })).toBeVisible();
});

for (const [item, width, scheme] of [["Already in two", 390, "light"], ["201 projects, and the longest names", 390, "dark"], ["12 assets, some in it", 1440, "dark"]] as const) {
  test(`${item} at ${width}, ${scheme}: it fits, reads and can be pressed`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.setViewportSize({ width, height: 844 });
    await open(page, item);
    await expect(all(page)).toBeVisible();
    const d = dialog(page);
    expect(await d.evaluate((el) => [...el.querySelectorAll("*")].filter((x) => x.scrollWidth > x.clientWidth + 1 && ["auto", "scroll"].includes(getComputedStyle(x).overflowX)).length)).toBe(0);
    if (width === 390) {
      const small = await d.evaluate((el) => [...el.querySelectorAll("button,input")].map((x) => ({ x, r: (x.closest("label") ?? x).getBoundingClientRect() }))
        .filter(({ r }) => r.width > 0 && (r.height < 43.5 || r.width < 43.5)).map(({ x, r }) => `${x.getAttribute("aria-label") ?? x.textContent} ${Math.round(r.width)}x${Math.round(r.height)}`));
      expect(small).toEqual([]);
    }
    const { violations } = await new AxeBuilder({ page }).include("[role=dialog]").analyze();
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([]);
  });
}
