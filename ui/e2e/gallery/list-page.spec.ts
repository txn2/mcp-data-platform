import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/list-page");
  await page.getByRole("heading", { name: "List pages" }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const list = (page: Page) => specimen(page, "A list");
const shot = async (page: Page, name: string) => {
  if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/${name}.png` });
};
/** The filters that have no room in the bar are behind one button. */
async function onlyStarred(page: Page) {
  await list(page).getByRole("button", { name: "More filters" }).click();
  const filters = page.getByRole("dialog", { name: "Filters" });
  await filters.getByRole("group", { name: "Starred" }).getByRole("checkbox").check();
  await filters.getByRole("button", { name: /^Show / }).click();
  await expect(filters).toHaveCount(0);
}
const phone = (page: Page) => page.setViewportSize({ width: 390, height: 844 });

test("the count is exact, or says that it is not", async ({ page }) => {
  await expect(list(page)).toContainText("138 assets");
  await list(page).getByRole("searchbox").fill("week 5");
  await expect(list(page)).toContainText("2 of 138 assets, best matches first");
  await expect(specimen(page, "Counted only so far, in groups, to read")).toContainText("More than 10,000 events");
});

test("a filter stays open while several are chosen, and each goes on its own", async ({ page }) => {
  const owner = list(page).getByRole("search").getByRole("button", { name: /^Owner/ });
  await owner.click();
  const panel = page.getByRole("dialog", { name: "Owner" });
  await expect(panel.getByRole("checkbox").first()).toBeFocused();
  await panel.getByRole("checkbox", { name: /Priya Shah/ }).check();
  await panel.getByRole("checkbox", { name: /Sam Ortiz/ }).check();
  await shot(page, "filter-1440");
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(owner).toBeFocused();
  await onlyStarred(page);
  const remove = list(page).getByRole("button", { name: /^Remove Owner: / });
  await expect(remove).toBeVisible();
  await remove.press("Enter");
  await expect(list(page).getByRole("button", { name: "Remove Starred" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(list(page).getByRole("searchbox")).toBeFocused();
  await expect(list(page)).toContainText("138 assets");
});

test("everything can be cleared at once, and taken back", async ({ page }) => {
  const two = specimen(page, "Two filters");
  await two.getByRole("button", { name: "Clear all" }).click();
  await expect(two.getByRole("searchbox")).toHaveValue("");
  await page.locator("[data-slot=toast]").getByRole("button", { name: "Undo" }).click();
  await expect(two.getByRole("searchbox")).toHaveValue("week 5");
  await expect(two.getByRole("button", { name: /^Remove Kind/ })).toBeVisible();
});

test("a column that says the same on every row is said once", async ({ page }) => {
  const two = specimen(page, "Two filters");
  await expect(two).toContainText("On every row: Status Published");
  await expect(two.getByRole("columnheader", { name: "Status" })).toHaveCount(0);
});

test("a heading orders the list by keyboard, and says which way", async ({ page }) => {
  const head = list(page).getByRole("columnheader", { name: "Name" });
  await head.getByRole("button").press("Enter");
  await expect(head).toHaveAttribute("aria-sort", "ascending");
  await head.getByRole("button").press("Enter");
  await expect(head).toHaveAttribute("aria-sort", "descending");
  await expect(list(page).getByRole("row").nth(1)).toContainText("Weekly sales by store, west");
});

test("a column that is asked for is shown, and what made room for it is said", async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 900 });
  await list(page).getByRole("button", { name: "Columns and sort" }).click();
  const panel = page.getByRole("dialog", { name: "Columns and sort" });
  await panel.getByRole("checkbox", { name: "Tags" }).check();
  await expect(list(page).getByRole("columnheader", { name: "Tags" })).toBeVisible();
  await expect(panel.getByRole("status")).toContainText("made room for it.");
  await shot(page, "columns-800");
  await panel.getByRole("combobox", { name: "Sort by" }).click();
  await page.getByRole("option", { name: "Size" }).click();
  await expect(panel).toBeVisible();
  await expect(panel.getByRole("button", { name: "Largest first" })).toBeVisible();
  await panel.getByRole("button", { name: "Reset columns" }).click();
  await expect(list(page).getByRole("columnheader", { name: "Tags" })).toHaveCount(0);
});

test("what is selected stays through pages and filters, and says how much is out of sight", async ({ page }) => {
  await list(page).getByRole("checkbox", { name: "Select all on this page" }).check();
  const bar = page.getByRole("region", { name: "Selected in Assets", exact: true });
  await expect(bar).toContainText("50 selected");
  await list(page).getByRole("button", { name: "Next page" }).click();
  await expect(list(page).getByRole("heading", { name: "Assets" })).toBeFocused();
  await expect(bar).toContainText("50 selected 50 not on this page");
  await list(page).getByRole("searchbox").fill("week 51");
  await expect(bar).toContainText("49 not on this page");
  await bar.getByRole("button", { name: "Show them" }).click();
  await expect(list(page)).toContainText("1 of 138 assets");
  await list(page).getByRole("searchbox").fill("");
  await list(page).getByRole("button", { name: "Remove Selected assets" }).click();
  await bar.getByRole("button", { name: "Select all 138" }).click();
  await expect(bar).toContainText("138 selected");
  await bar.getByRole("button", { name: "Clear" }).click();
  await expect(bar).toHaveCount(0);
});

test("Shift takes every row in between", async ({ page }) => {
  const boxes = list(page).getByRole("checkbox", { name: /^Select (?!all)/ });
  await boxes.nth(1).click();
  await boxes.nth(4).click({ modifiers: ["Shift"] });
  await expect(page.getByRole("region", { name: "Selected in Assets", exact: true })).toContainText("4 selected");
});

test("a list is kept under a name, and says when it no longer is as saved", async ({ page }) => {
  await list(page).getByRole("searchbox").fill("sales");
  const views = list(page).getByRole("button", { name: "Views" });
  await views.click();
  await page.getByRole("menuitem", { name: "Save this list as a view…" }).click();
  await page.getByRole("dialog").getByRole("textbox", { name: "Name" }).fill("Sales only");
  await page.getByRole("dialog").getByRole("button", { name: "Save view" }).click();
  await expect(list(page).getByRole("heading", { name: "Sales only" })).toBeVisible();
  await onlyStarred(page);
  await expect(list(page).getByRole("heading", { name: "Sales only changed" })).toBeVisible();
  await list(page).getByRole("button", { name: "Back to the saved view" }).click();
  await expect(list(page).getByRole("heading", { name: "Sales only", exact: true })).toBeVisible();
  await views.click();
  await page.getByRole("menuitem", { name: "Delete this view" }).click();
  await expect(list(page).getByRole("heading", { name: "Assets", exact: true })).toBeVisible();
});

test("names that begin alike are told apart by their ends, and shown whole on focus", async ({ page }) => {
  const long = specimen(page, "Long names, some selected");
  const name = long.getByRole("link", { name: /store 003$/ });
  const end = name.getByText("store 003");
  const [link, tail] = [(await name.boundingBox())!, (await end.boundingBox())!];
  expect(tail.x + tail.width).toBeLessThanOrEqual(link.x + link.width + 1);
  await name.focus();
  await expect(page.getByRole("tooltip")).toContainText("store 003");
});

test("on a phone the bar holds search, and the rest is one press away", async ({ page }) => {
  await phone(page);
  await expect(list(page).getByRole("table")).toHaveCount(0);
  await list(page).getByRole("button", { name: "Filters and sort" }).click();
  const sheet = page.getByRole("dialog", { name: "Filters and sort" });
  await sheet.getByRole("checkbox", { name: /Priya Shah/ }).check();
  await expect(sheet.getByRole("button", { name: /^Show \d+ assets$/ })).toBeVisible();
  await shot(page, "sheet-390");
  await sheet.getByRole("button", { name: /^Show/ }).click();
  await expect(list(page).getByRole("button", { name: "Remove Owner: Priya Shah" })).toBeVisible();
});

test("on a phone rows are chosen after pressing Select, and the bar stays in view", async ({ page }) => {
  await phone(page);
  await expect(list(page).getByRole("checkbox")).toHaveCount(0);
  await list(page).getByRole("button", { name: "Select", exact: true }).click();
  await list(page).getByRole("checkbox", { name: /^Select (?!these)/ }).nth(2).check();
  const bar = page.getByRole("region", { name: "Selected in Assets", exact: true });
  await expect(bar).toBeInViewport();
  await shot(page, "chosen-390");
  await bar.getByRole("button", { name: "Actions" }).click();
  await expect(page.getByRole("menuitem", { name: "Move to Trash…" })).toBeVisible();
});

test("on a phone a long name keeps its end", async ({ page }) => {
  await phone(page);
  const row = specimen(page, "Long names, some selected").getByRole("listitem").nth(2);
  await expect(row.locator("bdi").first()).toHaveText(/… store 003$/);
  await row.scrollIntoViewIfNeeded();
  await shot(page, "long-390");
});

test("a list of what happened stands in days, and a row opens beside it", async ({ page }) => {
  const days = specimen(page, "Day by day, and one row beside it");
  await expect(days.getByRole("heading", { name: "Yesterday" })).toBeVisible();
  await days.getByRole("button", { name: "Show 3 new changes" }).click();
  await expect(days.getByRole("heading", { name: "Changes" })).toBeFocused();
  await days.getByRole("link").first().click();
  const sheet = page.getByRole("dialog", { name: "Change" });
  await page.keyboard.press("j");
  await expect(sheet.getByText("2 of 9")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(days.getByRole("link").nth(1)).toBeFocused();
});

test("what a row says narrows the list, and the cursor goes to what takes that off", async ({ page }) => {
  const days = specimen(page, "Day by day, and one row beside it");
  await days.getByRole("button", { name: /^Actions for/ }).first().click();
  await page.getByRole("menuitem", { name: "Only changes of this person" }).click();
  await expect(days.getByRole("button", { name: /^Remove Person: / })).toBeVisible();
});
