import { expect, test, type Page } from "@playwright/test";

const part = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const shots = process.env.GALLERY_SHOTS;
const shoot = async (page: Page, file: string) => {
  if (shots) await page.screenshot({ path: `${shots}/${file}.png` });
};
const compare = (page: Page) => page.getByRole("dialog", { name: "Compare versions" });

test.beforeEach(({ page }) => page.goto("/portal/gallery/version-history"));

test("what changed is one press away, in words, with the way to each change", async ({ page }) => {
  await part(page, "A page").getByRole("button", { name: "What changed in version 12" }).click();
  const window = compare(page);
  await expect(window.getByRole("button", { name: /^Before: Version 11/ })).toBeVisible();
  await expect(window.getByRole("button", { name: /^After: Version 12 \(current\)/ })).toBeVisible();
  await expect(window.getByRole("radio", { name: "Words" })).toBeChecked();
  await expect(window.getByText("Closed and seasonal stores are listed at the end.")).toBeVisible();
  await expect(window.getByText(/<p>/)).toHaveCount(0);
  await window.getByRole("button", { name: "The next change" }).click();
  await expect(window.getByText(/^1 of \d places$/)).toBeVisible();
  await shoot(page, "vh-compare");
  await window.getByText("Side by side").click();
  await window.getByText("Code", { exact: true }).click();
  await expect(window.getByText("<p>Closed and seasonal stores are listed at the end.</p>")).toBeVisible();
  await shoot(page, "vh-side");
  await window.getByRole("button", { name: "Done" }).click();
  await expect(part(page, "A page").getByRole("button", { name: "What changed in version 12" })).toBeFocused();
});

test("the same version is never on both sides, and an incomplete one says why", async ({ page }) => {
  await part(page, "A page").getByRole("button", { name: "Compare" }).click();
  const before = compare(page).getByRole("button", { name: /^Before/ });
  await before.click();
  const chooser = page.getByRole("dialog", { name: "Choose the version before" });
  await expect(chooser.getByRole("searchbox")).toBeFocused();
  await expect(chooser.getByRole("button", { name: /^Version 12/ })).toBeDisabled();
  await expect(chooser.getByRole("button", { name: /^Version 8/ })).toContainText("Incomplete, so it cannot be compared");
  await shoot(page, "vh-chooser");
  await page.keyboard.type("alex");
  await expect(chooser.getByRole("listitem")).toHaveCount(2);
  await chooser.getByRole("button", { name: /^Version 4/ }).click();
  await expect(before).toBeFocused();
  await expect(before).toHaveAccessibleName(/Version 4/);
  await expect(compare(page).getByText("Version 8 is incomplete and cannot be compared, so its changes are part of what you see here.")).toBeVisible();
  await compare(page).getByRole("button", { name: "Swap the two versions" }).click();
  await expect(compare(page).getByRole("button", { name: /^After: Version 4/ })).toBeVisible();
});

test("a version opens as a page, goes to its neighbours, and what changed comes back to it", async ({ page }) => {
  await part(page, "A page").getByRole("button", { name: "Open version 9" }).click();
  const window = page.getByRole("dialog", { name: "Version 9" });
  await expect(window.getByRole("radio", { name: "Page" })).toBeChecked();
  await expect(window.getByText("What visitors see")).toBeVisible();
  await expect(window.getByText("Opening the file")).toHaveCount(0);
  await expect(window.locator("iframe")).toBeVisible();
  await shoot(page, "vh-view");
  await window.getByRole("button", { name: "What changed" }).click();
  await expect(compare(page)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(window.getByRole("button", { name: "What changed" })).toBeFocused();
  await window.getByRole("button", { name: "Older version" }).click();
  await expect(page.getByRole("dialog", { name: "Version 8" }).getByText(/This version is incomplete/)).toBeVisible();
});

test("going back asks, says what it does, and can be undone", async ({ page }) => {
  const list = part(page, "A page");
  await list.getByRole("button", { name: "More for version 9" }).click();
  await page.getByRole("menuitem", { name: /Go back to this version/ }).click();
  const question = page.getByRole("dialog", { name: "Go back to version 9?" });
  await expect(question).toContainText("A new version 13 is made from it and becomes the current one. Every version in between is kept, so you can undo this.");
  await shoot(page, "vh-back");
  await question.getByRole("button", { name: "Go back" }).click();
  await expect(question).toHaveCount(0);
  await expect(list.getByText("Version 13", { exact: true })).toBeVisible();
  await expect(list.getByText("Went back to version 9")).toBeVisible();
  await expect(list.getByRole("button", { name: "More for version 9" })).toBeFocused();
});

test("going back that fails changes nothing, and can be tried again from there", async ({ page }) => {
  const list = part(page, "Going back fails");
  await list.getByRole("button", { name: "Open version 1" }).click();
  await page.getByRole("button", { name: "Go back to this version" }).click();
  const question = page.getByRole("dialog", { name: "Go back to version 1?" });
  await question.getByRole("button", { name: "Go back" }).click();
  await expect(question.getByRole("alert")).toHaveText("That did not work, and nothing was changed. Try again.");
  await question.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(list.getByText("Version 4", { exact: true })).toBeVisible();
});

test("many versions are found by number, and shown a part at a time", async ({ page }) => {
  const list = part(page, "Many");
  await list.getByRole("button", { name: "Show 50 more of 240" }).click();
  await expect(list.getByRole("button", { name: "Open version 240" })).toBeFocused();
  await list.getByRole("searchbox", { name: "Find a version" }).fill("version 7");
  await expect(list.getByRole("listitem").first()).toContainText("Version 7");
});

test("a huge change is quick, and one that cannot be read is named", async ({ page }) => {
  await part(page, "4,000 lines changed").getByRole("button", { name: "Compare" }).click();
  await expect(compare(page).getByRole("button", { name: "Show the rest" })).toBeVisible();
  await page.keyboard.press("Escape");
  await part(page, "One could not be read").getByRole("button", { name: "Compare" }).click();
  await expect(compare(page).getByText("Version 91 could not be read.")).toBeVisible();
  await expect(compare(page).getByText("Version 92 is fine.")).toBeVisible();
  await shoot(page, "vh-unread");
  await compare(page).getByRole("button", { name: "Try again" }).click();
  await expect(compare(page).getByTestId("version-compare-lines")).toBeVisible();
});

test("someone who can only view is not offered to go back", async ({ page }) => {
  const list = part(page, "Someone who can view");
  await list.getByRole("button", { name: "Open version 1" }).click();
  await expect(page.getByRole("dialog").getByRole("button", { name: "Done" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Go back/ })).toHaveCount(0);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test("the windows fill the screen, in one column", async ({ page }) => {
    await part(page, "A page").getByRole("button", { name: "What changed in version 12" }).click();
    await expect(compare(page).getByText("Side by side")).toHaveCount(0);
    await shoot(page, "vh-compare-phone");
    await compare(page).getByRole("button", { name: "Done" }).click();
    await part(page, "A page").getByRole("button", { name: "Open version 9" }).click();
    await expect(page.getByRole("dialog").locator("iframe")).toBeVisible();
    await shoot(page, "vh-view-phone");
    const wide = await page.getByRole("dialog").evaluate((el) => el.scrollWidth - el.clientWidth);
    expect(wide).toBe(0);
  });
});
