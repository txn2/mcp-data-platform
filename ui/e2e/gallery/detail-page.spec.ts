import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/detail-page");
  await page.getByRole("heading", { name: "Detail pages" }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const site = (page: Page) => specimen(page, "One thing");
const facts = (page: Page) => specimen(page, "Changing a fact");
const shot = async (page: Page, name: string) => {
  if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/${name}.png` });
};
const phone = (page: Page) => page.setViewportSize({ width: 390, height: 844 });

test("the first screen says what it is, whether it works and what waits", async ({ page }) => {
  await expect(site(page).getByRole("heading", { level: 1, name: "Store finder" })).toBeVisible();
  await expect(site(page).getByRole("status").first()).toHaveText("Online");
  await expect(site(page).getByText("Version 14, released 3 days ago")).toBeVisible();
  await expect(site(page).getByRole("group", { name: "Needs attention" }).getByRole("listitem")).toHaveCount(2);
});

test("more that waits comes on request, with the cursor on the next one", async ({ page }) => {
  const wrong = specimen(page, "Something is wrong, and much waits");
  await wrong.getByRole("button", { name: "3 more" }).click();
  const waits = wrong.getByRole("group", { name: "Needs attention" });
  await expect(waits.getByRole("listitem")).toHaveCount(5);
  await expect(waits.getByRole("button").nth(2)).toBeFocused();
});

test("a long description is cut, and shown on request", async ({ page }) => {
  const wrong = specimen(page, "Something is wrong, and much waits");
  await wrong.getByRole("button", { name: "Show more" }).click();
  await expect(wrong.getByRole("button", { name: "Show less" })).toBeFocused();
});

test("the tabs answer the arrow keys", async ({ page }) => {
  await site(page).getByRole("tab", { name: "Overview" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(site(page).getByRole("tab", { name: "Releases 14" })).toBeFocused();
  await expect(site(page).getByRole("tabpanel")).toContainText("Version 7");
  await page.keyboard.press("End");
  await expect(site(page).getByRole("tab", { name: "History" })).toHaveAttribute("aria-selected", "true");
});

test("on a phone the last tab comes into view, and the facts are folded", async ({ page }) => {
  await phone(page);
  const tab = site(page).getByRole("tab", { name: "History" });
  await expect(tab).not.toBeInViewport();
  await site(page).getByRole("tab", { name: "Overview" }).focus();
  await page.keyboard.press("End");
  await expect(tab).toBeInViewport({ ratio: 1 });
  await expect(site(page).getByRole("complementary")).toBeHidden();
  await site(page).getByText("Owner Priya Shah").click();
  await expect(site(page).getByRole("complementary")).toBeVisible();
  await shot(page, "folded-390");
});

test("a fact is changed where it is read, and can be put back", async ({ page }) => {
  await facts(page).getByRole("button", { name: "Change name" }).click();
  const field = facts(page).getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();
  await field.fill("Shop finder");
  await shot(page, "edit-1440");
  await page.keyboard.press("Enter");
  await expect(facts(page).getByRole("button", { name: "Change name" })).toBeFocused();
  await expect(facts(page)).toContainText("Shop finder");
  await expect(page.getByText("Name saved")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(facts(page)).toContainText("Store finder");
});

test("Escape asks before it drops what was typed, and not when nothing was", async ({ page }) => {
  await facts(page).getByRole("button", { name: "Add a region" }).click();
  await page.keyboard.press("Escape");
  await expect(facts(page).getByRole("button", { name: "Add a region" })).toBeFocused();
  await page.keyboard.press("Enter");
  await page.keyboard.type("North");
  await page.keyboard.press("Escape");
  const question = page.getByRole("dialog", { name: "Discard changes to region?" });
  await question.getByRole("button", { name: "Keep editing" }).click();
  await expect(facts(page).getByRole("textbox", { name: "Region" })).toHaveValue("North");
  await facts(page).getByRole("textbox", { name: "Region" }).focus();
  await page.keyboard.press("Escape");
  await question.getByRole("button", { name: "Discard" }).click();
  await expect(facts(page).getByRole("button", { name: "Add a region" })).toBeVisible();
});

test("a save that failed keeps the text and says why", async ({ page }) => {
  await facts(page).getByRole("button", { name: "Change main color" }).click();
  await facts(page).getByRole("textbox", { name: "Main color" }).fill("Green");
  await facts(page).getByRole("button", { name: "Save" }).click();
  await expect(facts(page).getByText("Your changes could not be saved: the connection was lost. Your entries are kept.")).toBeVisible();
  await expect(facts(page).getByRole("textbox", { name: "Main color" })).toHaveValue("Green");
});

test("a change by somebody else is shown beside mine, and I choose", async ({ page }) => {
  const change = async () => {
    await facts(page).getByRole("button", { name: "Change short name" }).click();
    await facts(page).getByRole("textbox", { name: "Short name" }).fill("mine");
    await facts(page).getByRole("button", { name: "Save" }).click();
    await expect(facts(page).getByRole("alert")).toContainText("Jordan Lee changed this");
  };
  await change();
  await shot(page, "clash-1440");
  await facts(page).getByRole("button", { name: "Use their version" }).click();
  await expect(facts(page)).toContainText("saved while you were typing");
  await change();
  await facts(page).getByRole("button", { name: "Use my version" }).click();
  await expect(facts(page)).toContainText("mine");
  await expect(facts(page).getByRole("alert")).toHaveCount(0);
});

test("somebody who can only look sees no way to change it, and no empty fact", async ({ page }) => {
  const look = specimen(page, "Only to look at");
  await expect(look.getByRole("button", { name: /^(Change|Add) (owner|tags|an|who)/ })).toHaveCount(0);
  await expect(look.getByText("Tell when it goes offline")).toHaveCount(0);
});

test("a page that is not there says so, and where to go", async ({ page }) => {
  await expect(specimen(page, "Deleted")).toContainText("It cannot be restored.");
  await expect(specimen(page, "Not yours, or not there").getByRole("button", { name: "Go to Sites" })).toBeVisible();
  await expect(specimen(page, "Did not load").getByRole("button", { name: "Try again" })).toBeVisible();
});

test("a few ways to see one thing are one control of tabs", async ({ page }) => {
  const ways = specimen(page, "A few ways to see one thing");
  await ways.getByRole("tab", { name: "Source" }).click();
  await expect(ways.getByRole("tabpanel")).toHaveText("The text it is made from.");
  await shot(page, "ways-1440");
});
