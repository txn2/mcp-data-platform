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
  await box.getByRole("button", { name: "Restore previous description" }).click();

  const question = page.getByRole("alertdialog", { name: "Restore the description?" }).or(page.getByRole("dialog", { name: "Restore the description?" }));
  await expect(question).toContainText("and the web shop");
  await expect(question).toContainText("Receipts.");
  await expect(question).toContainText("This also reverts a newer change: Priya Shah’s change, 42 min ago.");
  await expect(question).toContainText("All changes are kept in the history.");
  await question.getByRole("button", { name: "Restore" }).click();
  await expect(question).toBeHidden();
  await expect(box.locator("[data-line]").first()).toContainText("You restored the previous description");
  await expect(box.locator("[data-line]").first().getByRole("button")).toBeFocused();
  await expect(box).toContainText("The description already has the previous value.");
  await expect(box.locator("[data-line]")).toHaveCount(8);
});

test("a refused put back says so, changes nothing, and can be tried again", async ({ page }) => {
  const box = specimen(page, "Putting back is refused once");
  const change = box.getByRole("button", { name: /changed the tags/ });
  await change.click();
  await box.getByRole("button", { name: "Restore previous tags" }).click();
  await page.getByRole("button", { name: "Restore" }).click();
  await expect(page.getByText("The previous value could not be restored: the connection was lost")).toBeVisible();
  await expect(page.getByRole("button", { name: "Try again" })).toHaveCount(1);
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(3);
  await box.getByRole("button", { name: "Restore previous tags" }).click();
  await page.getByRole("button", { name: "Restore" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(4);
});

test("a failed run is never folded into the runs around it, also when filtered", async ({ page }) => {
  const box = specimen(page, "An automation: its runs");
  const lines = box.locator("[data-line]");
  await expect(lines.nth(0)).toContainText("The schedule started it 3 times, all done");
  await expect(lines.nth(1)).toContainText("Failed: the warehouse did not answer");
  await expect(lines.nth(2)).not.toContainText("times");
  await box.getByRole("combobox", { name: "Type" }).click();
  await page.getByRole("option", { name: "Done", exact: true }).click();
  await expect(box.getByRole("status").filter({ hasText: "62 of 64" })).toBeVisible();
  await expect(lines.nth(0)).toContainText("3 times");
  await box.getByRole("button", { name: "Clear filters" }).click();
  await expect(box.getByRole("searchbox", { name: "Search history" })).toBeFocused();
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
  await box.getByRole("button", { name: "Show 14 older (14 remaining)" }).click();
  await box.getByRole("button", { name: "Show older" }).click();
  await expect(box.getByText("More entries could not be loaded.")).toBeVisible();
  await box.getByRole("button", { name: "Try again" }).click();
  await box.getByRole("button", { name: "Show older" }).click();
  await expect(box.getByText("Runs are kept for a year. Older ones were deleted.")).toBeVisible();
});

test("finding looks in every entry, and says when nothing matches", async ({ page }) => {
  const box = specimen(page, "A table: its history");
  const find = box.getByRole("searchbox", { name: "Search history" });
  await find.fill("found this table");
  await expect(box.locator("[data-line]")).toHaveCount(1);
  await expect(box.getByRole("status").filter({ hasText: "1 of 7" })).toBeVisible();
  await find.fill("nowhere at all");
  await expect(box.getByText("No results.")).toBeVisible();
  await find.press("Escape");
  await expect(box.locator("[data-line]")).toHaveCount(7);
});

test("a comment names a colleague and a work item by keyboard", async ({ page }) => {
  const box = specimen(page, "Writing a comment");
  const write = box.getByRole("textbox", { name: "Write a comment" });
  await write.click();
  await page.keyboard.type("Ask @len");
  const offers = box.getByRole("listbox", { name: "Suggestions" });
  await expect(offers.getByRole("option")).toHaveCount(2);
  await page.keyboard.press("ArrowDown");
  await expect(offers.getByRole("option", { name: /Lena Abara/ })).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await expect(offers).toBeHidden();
  await expect(write).toBeFocused();
  await page.keyboard.type("about #order");
  await expect(offers.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(write).toHaveValue("Ask @lena.fischer(example.com) about OPS-27 ");
});

test("new entries wait until asked for", async ({ page }) => {
  const box = specimen(page, "New while you read");
  await expect(box.locator("[data-line]")).toHaveCount(6);
  await box.getByRole("button", { name: "Show 1 new entry" }).click();
  await expect(box.locator("[data-line]")).toHaveCount(7);
  await expect(box.locator("[data-line]").first().getByRole("button")).toBeFocused();
});
