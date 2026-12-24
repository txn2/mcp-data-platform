import { expect, test, type Page } from "@playwright/test";

const specimen = (page: Page, name: string) => page.locator("[data-specimen]").filter({ has: page.getByRole("heading", { name, exact: true }) });

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/history-and-discussion");
  await page.getByRole("heading", { name: "History and discussion" }).waitFor();
});

test("before, after and putting back are one press away, and putting back is one more entry", async ({ page }) => {
  const box = specimen(page, "A table: its history");
  await expect(box.getByText("and the web shop")).toHaveCount(0);
  const wrote = box.getByRole("button", { name: /Lena Fischer wrote the description/ });
  await wrote.focus();
  await page.keyboard.press("Enter");
  await expect(wrote).toHaveAttribute("aria-expanded", "true");
  await box.getByRole("button", { name: "Put the description back as before this" }).click();

  const question = page.getByRole("alertdialog", { name: "Put the description back?" }).or(page.getByRole("dialog", { name: "Put the description back?" }));
  await expect(question).toContainText("and the web shop");
  await expect(question).toContainText("Receipts.");
  await expect(question).toContainText("This also takes back a newer change: Priya Shah’s change, 42 min ago.");
  await expect(question).toContainText("All of it stays in this history.");
  await question.getByRole("button", { name: "Put it back" }).click();
  await expect(question).toBeHidden();
  await expect(box.locator("[data-line]").first()).toContainText("You put the description back");
  await expect(box.locator("[data-line]").first().getByRole("button")).toBeFocused();
  await expect(box).toContainText("The description is already as it was before this.");
  await expect(box.locator("[data-line]")).toHaveCount(8);
});

test("a refused put back says so, changes nothing, and can be tried again", async ({ page }) => {
  const box = specimen(page, "Putting back is refused once");
  const change = box.getByRole("button", { name: /changed the tags/ });
  await change.click();
  await box.getByRole("button", { name: "Put the tags back as before this" }).click();
  await page.getByRole("button", { name: "Put it back" }).click();
  await expect(page.getByText("It was not put back: the connection dropped. Nothing has changed.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Try again" })).toHaveCount(1);
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(3);
  await box.getByRole("button", { name: "Put the tags back as before this" }).click();
  await page.getByRole("button", { name: "Put it back" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(4);
});

test("a failed run is never folded into the runs around it, also when filtered", async ({ page }) => {
  const box = specimen(page, "An automation: its runs");
  const lines = box.locator("[data-line]");
  await expect(lines.nth(0)).toContainText("The schedule started it 3 times, all done");
  await expect(lines.nth(1)).toContainText("Failed: the warehouse did not answer");
  await expect(lines.nth(2)).not.toContainText("times");
  await box.getByRole("combobox", { name: "What" }).click();
  await page.getByRole("option", { name: "Done", exact: true }).click();
  await expect(box.getByRole("status").filter({ hasText: "62 of 64" })).toBeVisible();
  await expect(lines.nth(0)).toContainText("3 times");
  await box.getByRole("button", { name: "Show everything" }).click();
  await expect(box.getByRole("searchbox", { name: "Find in this history" })).toBeFocused();
});

test("repeats open to eight, then to all of them", async ({ page }) => {
  const box = specimen(page, "An automation: its runs");
  const many = box.getByRole("button", { name: /started it 26 times, all done/ });
  await many.click();
  await expect(many.locator("xpath=..").locator("[data-line]")).toHaveCount(8);
  await box.getByRole("button", { name: "Show all 26" }).click();
  await expect(many.locator("xpath=..").locator("[data-line]")).toHaveCount(26);
  await expect(many.locator("xpath=..").locator("[data-line]").nth(8).getByRole("link")).toBeFocused();
});

test("older entries come on request, a failure keeps the rest, and the end is named", async ({ page }) => {
  const box = specimen(page, "An automation: its runs");
  await box.getByRole("button", { name: "Show 14 older. 14 are left" }).click();
  await box.getByRole("button", { name: "Show older" }).click();
  await expect(box.getByText("The next ones could not be loaded.")).toBeVisible();
  await box.getByRole("button", { name: "Try again" }).click();
  await box.getByRole("button", { name: "Show older" }).click();
  await expect(box.getByText("Runs are kept for a year. Older ones were deleted.")).toBeVisible();
});

test("finding looks in what people wrote, and says when nothing matches", async ({ page }) => {
  const box = specimen(page, "A work item: comments and history");
  const find = box.getByRole("searchbox", { name: "Find in this history" });
  await find.fill("its own table");
  await expect(box.locator("[data-line]")).toHaveCount(1);
  await expect(box.getByRole("status").filter({ hasText: "1 of 7" })).toBeVisible();
  await find.fill("nowhere at all");
  await expect(box.getByText("Nothing matches.")).toBeVisible();
  await find.press("Escape");
  await expect(box.locator("[data-line]")).toHaveCount(7);
});

test("a comment names a colleague by keyboard, and says who is told", async ({ page }) => {
  const box = specimen(page, "A work item: comments and history");
  const write = box.getByRole("textbox", { name: "Write a comment" });
  await write.click();
  await page.keyboard.type("Ask @len");
  const people = box.getByRole("listbox", { name: "People" });
  await expect(people.getByRole("option")).toHaveCount(2);
  await page.keyboard.press("ArrowDown");
  await expect(people.getByRole("option", { name: /Lena Abara/ })).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await expect(people).toBeHidden();
  await expect(write).toBeFocused();
  await page.keyboard.type("today");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(box.getByText("Posted. Lena Fischer is told")).toBeVisible();
  await expect(write).toHaveValue("");
  await expect(box.locator("[data-line]").first()).toContainText("Ask @Lena Fischer today");
});

test("a comment that was not posted keeps its text", async ({ page }) => {
  const box = specimen(page, "Posting is refused once");
  const write = box.getByRole("textbox", { name: "Write a comment" });
  await write.fill("Looks good");
  await box.getByRole("button", { name: "Post", exact: true }).click();
  await expect(box.getByRole("alert")).toHaveText("It was not posted: the connection dropped. Your text is still here.");
  await expect(write).toHaveValue("Looks good");
  await box.getByRole("button", { name: "Try again" }).click();
  await expect(write).toHaveValue("");
});

test("a reply that was started is never lost without asking", async ({ page }) => {
  const box = specimen(page, "A work item: comments and history");
  await box.getByRole("button", { name: "Reply", exact: true }).click();
  const reply = box.getByRole("textbox", { name: "Reply" });
  await expect(reply).toBeFocused();
  await page.keyboard.type("On it");
  await page.keyboard.press("Escape");
  const question = page.getByRole("alertdialog", { name: "Leave without posting?" }).or(page.getByRole("dialog", { name: "Leave without posting?" }));
  await question.getByRole("button", { name: "Keep writing" }).click();
  await expect(reply).toHaveValue("On it");
  await expect(reply).toBeFocused();
  await page.keyboard.press("Escape");
  await question.getByRole("button", { name: "Leave without posting" }).click();
  await expect(reply).toBeHidden();
  await expect(box.getByRole("button", { name: "Reply", exact: true })).toBeFocused();
});

test("resolving folds the conversation to one line, and a reply opens it again", async ({ page }) => {
  const box = specimen(page, "A work item: comments and history");
  await box.getByRole("button", { name: "Resolve", exact: true }).click();
  const line = box.getByRole("button", { name: /Resolved: You, 1 message/ });
  await expect(line).toBeFocused();
  await expect(box.getByRole("button", { name: "Resolve", exact: true })).toHaveCount(0);
  await page.keyboard.press("Enter");
  await box.getByRole("button", { name: "Reply and open it again" }).click();
  await page.keyboard.type("Still twice today");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(line).toHaveCount(0);
  await expect(box.locator("[data-line]").first()).toContainText("Still twice today");
});

test("new entries wait until asked for", async ({ page }) => {
  const box = specimen(page, "New while you read");
  await expect(box.locator("[data-line]")).toHaveCount(6);
  await box.getByRole("button", { name: "Show 1 new entry" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(7);
  await expect(box.locator("[data-line]").first().getByRole("button")).toBeFocused();
});
