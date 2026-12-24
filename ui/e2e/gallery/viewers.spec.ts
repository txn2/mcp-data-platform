import { expect, test, type Page } from "@playwright/test";

const part = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/viewers");
  await expect(part(page, "Table (CSV)").getByRole("columnheader", { name: "Store" })).toBeVisible();
  // Every viewer is on this one page, which the development server sends as
  // well over a thousand files. The PDF is the last to come.
  await expect(part(page, "PDF").getByText("of 3")).toBeVisible({ timeout: 60_000 });
});
test.describe.configure({ timeout: 120_000 });

test("every row of a file is reached, and a search looks through all of them", async ({ page }) => {
  const table = part(page, "Table (CSV)");
  await expect(table.getByText("240 rows, 6 columns")).toBeVisible();
  await expect(table.getByRole("button", { name: "Open row 200", exact: true })).toHaveCount(1);
  await expect(table.getByRole("button", { name: "Open row 201", exact: true })).toHaveCount(0);
  await table.getByRole("button", { name: "Next rows" }).click();
  await expect(table.getByRole("button", { name: "Open row 240", exact: true })).toHaveCount(1);
  await expect(table.getByText("201 to 240")).toBeVisible();

  await table.getByRole("searchbox", { name: "Find in all rows" }).fill("47,062");
  await expect(table.getByRole("button", { name: /^Open row/ })).toHaveCount(1);
  await expect(table.getByRole("button", { name: "Open row 7", exact: true })).toBeVisible();
  await expect(table.getByText("1 of 240 rows matches")).toBeVisible();
  await table.getByRole("searchbox").fill("no such store");
  await expect(table.getByRole("button", { name: /^Open row/ })).toHaveCount(0);
});

test("a row opens as a list of fields, moves to its neighbor and gives the cursor back", async ({ page }) => {
  const open = part(page, "Table (CSV)").getByRole("button", { name: "Open row 5", exact: true });
  await open.focus();
  await page.keyboard.press("Enter");
  const window = page.getByRole("dialog");
  await expect(window.getByTestId("row-detail-fields")).toContainText("Store 105");
  await window.getByRole("button", { name: /Next/ }).click();
  await expect(window.getByTestId("row-detail-fields")).toContainText("Store 106");
  await page.keyboard.press("Escape");
  await expect(window).toHaveCount(0);
  await expect(open).toBeFocused();
});

test("title rows are left out of the headings, and the header can be switched off", async ({ page }) => {
  const table = part(page, "Titles and uneven rows");
  await expect(table.getByText(/^The first 2 rows are titles/)).toBeVisible();
  await expect(table.getByRole("columnheader", { name: "District" })).toBeVisible();
  await table.getByRole("checkbox", { name: "Row 3 is the header" }).click();
  await expect(table.getByRole("columnheader", { name: "District" })).toHaveCount(0);
  await expect(table.getByRole("cell", { name: "Weekly sales by store" })).toBeVisible();
});

test("the sheets of a workbook are tabs that the arrow keys move between", async ({ page }) => {
  const book = part(page, "Workbook");
  await book.getByRole("tab", { name: "Summary" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(book.getByRole("tab", { name: "Returns" })).toHaveAttribute("aria-selected", "true");
  await expect(book.getByRole("tab", { name: "Returns" })).toBeFocused();
  await page.keyboard.press("End");
  await expect(book.getByRole("tab", { name: "Notes (hidden)" })).toBeFocused();
});

test("a PDF goes to the page that is typed and to each place a word is found", async ({ page }) => {
  const pdf = part(page, "PDF");
  const at = pdf.getByRole("textbox", { name: "Page", exact: true });
  await expect(pdf.getByText("of 3")).toBeVisible();
  await at.fill("3");
  await at.press("Enter");
  await expect(at).toHaveValue("3");
  await expect(pdf.getByRole("button", { name: "Next page" })).toBeDisabled();
  await pdf.getByRole("searchbox", { name: "Find in this PDF" }).fill("returns");
  const count = pdf.getByTestId("pdf-find-count");
  await expect(count).toHaveText(/^\d of [2-9]$/);
  const before = await count.textContent();
  await pdf.getByRole("button", { name: "Next match" }).click();
  await expect(count).not.toHaveText(before!);
});

test("a PDF with a password says a wrong one is wrong, and opens with the right one", async ({ page }) => {
  const pdf = part(page, "PDF with a password");
  const password = pdf.getByLabel("Password");
  await password.fill("shop");
  await pdf.getByRole("button", { name: "Open", exact: true }).click();
  await expect(pdf.getByRole("alert")).toHaveText("That password did not open it. Check capitals and try again.");
  await expect(password).toBeFocused();
  await password.fill("store");
  await password.press("Enter");
  await expect(pdf.locator(".pdfViewer .page").first()).toBeVisible();
  await expect(password).toHaveCount(0);
});

test("a JSON file is opened with the arrow keys and found by a value deep in it", async ({ page }) => {
  const json = part(page, "JSON");
  const tree = json.getByRole("tree");
  await tree.focus();
  await tree.getByText("report").click();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowRight");
  await expect(tree.getByRole("treeitem", { expanded: true })).toHaveCount(1);
  await json.getByRole("searchbox", { name: "Find a name or value" }).fill("Riverside");
  await expect(tree.getByText("Riverside")).toBeVisible();
});

test("a picture is made larger and fitted again", async ({ page }) => {
  const picture = part(page, "Picture");
  const width = async () => (await picture.getByRole("img").boundingBox())!.width;
  await expect(picture.getByRole("button", { name: "Fit" })).toHaveAttribute("aria-pressed", "true");
  const fitted = await width();
  await picture.getByRole("button", { name: "Larger" }).click();
  await expect.poll(width).toBeGreaterThan(fitted);
  await expect(picture.getByRole("button", { name: "Fit" })).toHaveAttribute("aria-pressed", "false");
  await picture.getByRole("button", { name: "Fit" }).click();
  await expect.poll(width).toBe(fitted);
});

test("an animation is still until it is played, and is moved by hand", async ({ page }) => {
  const motion = part(page, "Animation");
  await expect(motion.getByRole("button", { name: "Play" })).toBeVisible();
  const at = motion.getByRole("slider", { name: "Position" });
  await at.focus();
  await page.keyboard.press("End");
  await expect(motion.getByText("2.0 of 2.0 s")).toBeVisible();
});

test("a PDF that could not be made says why, and can be tried again", async ({ page }) => {
  const slides = part(page, "Slides");
  await slides.getByRole("button", { name: "Export PDF" }).click();
  await expect(slides.getByText("The PDF could not be made.")).toBeVisible();
  await expect(slides.getByText(/The page took too long to draw/)).toBeVisible();
  await slides.getByRole("button", { name: "Try again" }).click();
  await expect(slides.getByText("The PDF could not be made.")).toBeVisible();
  const making = part(page, "Making a PDF");
  await making.getByRole("button", { name: "Export PDF" }).click();
  await expect(making.getByRole("progressbar", { name: "Making the PDF" })).toBeVisible();
  await expect(making.getByRole("button", { name: "Export PDF" })).toBeDisabled();
});

test("a file that cannot be drawn says what is wrong, and never shows nothing", async ({ page }) => {
  for (const [name, says] of [
    ["Damaged PDF", "This PDF is damaged"],
    ["Diagram with a mistake", "This could not be drawn"],
    ["Chart without its numbers", "The numbers for this chart could not be loaded"],
    ["JSON with a mistake", "This is not valid JSON"],
    ["Workbook that cannot be read", "This workbook could not be read"],
    ["Sound that does not play", "This browser cannot play it"],
    ["Nothing in it", "This file is empty"],
  ] as const) {
    await expect(part(page, name).getByText(says)).toBeVisible();
  }
});

test("a preview fills the screen when asked, and closing it gives the cursor back", async ({ page }) => {
  const open = part(page, "Preview window").getByRole("button", { name: "Preview the file" });
  await open.click();
  const window = page.getByRole("dialog", { name: "weekly-sales-by-store.csv" });
  await expect(window.getByRole("columnheader", { name: "Store" })).toBeVisible();
  await expect(window.getByRole("link", { name: "Download" })).toHaveCount(1);
  await window.getByRole("button", { name: "Full screen" }).click();
  const size = page.viewportSize()!;
  await expect.poll(async () => (await window.boundingBox())!.width).toBe(size.width);
  await expect(window.getByRole("button", { name: "Leave full screen" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(window).toHaveCount(0);
  await expect(open).toBeFocused();
});

test("a preview that did not load can be tried again from the keyboard", async ({ page }) => {
  await part(page, "Preview that is not loaded").getByRole("button").click();
  const window = page.getByRole("dialog", { name: "lost.csv" });
  await expect(window.getByText("This file could not be loaded")).toBeVisible();
  await expect(window.getByRole("button", { name: "Try again" })).toBeVisible();
});
