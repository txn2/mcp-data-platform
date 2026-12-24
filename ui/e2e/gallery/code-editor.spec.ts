import { expect, test, type Page } from "@playwright/test";

const part = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const shots = process.env.GALLERY_SHOTS;
const shoot = async (page: Page, name: string, file: string) => {
  if (shots) await part(page, name).screenshot({ path: `${shots}/${file}.png` });
};

test.beforeEach(({ page }) => page.goto("/portal/gallery/code-editor"));

test("a file opens for reading, and Edit puts the cursor in the text", async ({ page }) => {
  const file = part(page, "A file");
  await expect(file.getByText("Reading")).toBeVisible();
  const text = file.getByRole("textbox", { name: "weekly_report.py" });
  await text.click();
  await page.keyboard.type("x");
  await expect(file.getByText("20 lines · 580 B")).toBeVisible();

  await file.getByRole("button", { name: "Edit" }).click();
  await expect(text).toBeFocused();
  await expect(file.getByText("All changes saved")).toBeVisible();
  await page.keyboard.type("# seen ");
  await expect(file.getByText("Unsaved changes")).toBeVisible();
  await page.keyboard.press("ControlOrMeta+s");
  await expect(file.getByText("All changes saved")).toBeVisible();
  await file.getByRole("button", { name: "Done" }).click();
  await expect(file.getByRole("button", { name: "Edit" })).toBeFocused();
});

test("Escape, then Tab, leaves the text; Tab alone indents", async ({ page }) => {
  const file = part(page, "A mistake");
  const text = file.getByRole("textbox", { name: "weekly-sales.json" });
  await text.click();
  await page.keyboard.press("ControlOrMeta+ArrowUp");
  await page.keyboard.press("Tab");
  await expect(text).toBeFocused();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Tab");
  await expect(file.getByRole("button", { name: "Go to it" })).toBeFocused();
});

test("a mistake is named in words, and tidying goes to it", async ({ page }) => {
  const file = part(page, "A mistake");
  await expect(file.getByText("Line 3: A comma is missing at the end of this line.")).toBeVisible();
  await shoot(page, "A mistake", "code-mistake");
  await file.getByRole("button", { name: "Tidy up" }).click();
  await expect(file.getByRole("button", { name: "Go to it" })).toBeFocused();
  await page.keyboard.press("Enter");
  await page.keyboard.press("End");
  await page.keyboard.type(",");
  await expect(file.getByText(/A comma is missing/)).toHaveCount(0);
  await file.getByRole("button", { name: "Tidy up" }).click();
  await expect(file.getByText("Tidied. Not saved yet.")).toBeVisible();
});

test("saving with a mistake asks first", async ({ page }) => {
  const file = part(page, "A file");
  await file.getByRole("button", { name: "Edit" }).click();
  await page.keyboard.type("x = (1 ");
  await page.keyboard.press("ControlOrMeta+s");
  const question = page.getByRole("alertdialog").or(page.getByRole("dialog"));
  await expect(question).toContainText("Save it with a mistake in it?");
  await expect(question).toContainText("The automation will fail the next time it runs.");
  await question.getByRole("button", { name: "Go back and fix it" }).click();
  await expect(file.getByText("Unsaved changes")).toBeVisible();
  await file.getByRole("button", { name: "Discard" }).click();
  await question.getByRole("button", { name: "Discard changes" }).click();
  await expect(file.getByText("Reading")).toBeVisible();
  await expect(file.getByText("20 lines · 580 B")).toBeVisible();
});

test("Find counts, goes on, and shows the place", async ({ page }) => {
  const file = part(page, "20,000 lines");
  await file.getByRole("textbox", { name: "rows.py" }).click();
  await page.keyboard.press("ControlOrMeta+f");
  await expect(file.getByRole("searchbox", { name: "Find in this file" })).toBeFocused();
  await page.keyboard.type("row_19999");
  await expect(file.getByText("1 of 1")).toBeVisible();
  await expect(file.locator(".cm-found-here")).toBeInViewport();
  await file.getByRole("searchbox").fill("row_");
  await expect(file.getByText("1 of 5,000 or more")).toBeVisible();
  await shoot(page, "20,000 lines", "code-find");
  await page.keyboard.press("Escape");
  await expect(file.getByRole("search")).toHaveCount(0);
});

test("a save that fails keeps the changes, and can be tried again", async ({ page }) => {
  const file = part(page, "Saving fails");
  await file.getByRole("button", { name: "Edit" }).click();
  await page.keyboard.press("Enter");
  await file.getByRole("button", { name: "Save" }).click();
  await expect(file.getByRole("alert")).toContainText("Your changes are still here.");
  await file.getByRole("button", { name: "Try again" }).click();
  await expect(file.getByText("All changes saved")).toBeVisible();
});

test("nothing is overwritten when someone else saved first", async ({ page }) => {
  const file = part(page, "Someone else saved first");
  await file.getByRole("button", { name: "Edit" }).click();
  await page.keyboard.type("# mine ");
  await file.getByRole("button", { name: "Save" }).click();
  await expect(file.getByText("Lena Fischer saved a newer version 4 minutes ago.")).toBeVisible();
  await expect(file.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  await shoot(page, "Someone else saved first", "code-newer");
  await file.getByRole("button", { name: "Use the newer version" }).click();
  await page.getByRole("button", { name: "Keep mine open" }).click();
  await file.getByRole("button", { name: "Save mine as the new version" }).click();
  await expect(file.getByText("All changes saved")).toBeVisible();
});

test("lines are chosen by pressing them, and commented on", async ({ page }) => {
  const file = part(page, "A file");
  await file.getByRole("button", { name: "Comment on lines" }).click();
  await file.locator(".cm-line", { hasText: "STORES_OPEN = 214" }).click();
  await expect(file.getByRole("button", { name: "Comment on line 4" })).toBeVisible();
  await file.locator(".cm-line", { hasText: "from datetime" }).click();
  await shoot(page, "A file", "code-lines");
  await file.getByRole("button", { name: "Comment on lines 2 to 4" }).click();
  const sheet = page.getByRole("dialog", { name: "Comment on lines 2 to 4" });
  await expect(sheet.getByRole("button", { name: "Post comment" })).toBeDisabled();
  await page.keyboard.type("Why 214?");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Keep writing" }).click();
  await sheet.getByRole("button", { name: "Post comment" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(file.getByRole("button", { name: "Comment on lines" })).toBeVisible();
});
