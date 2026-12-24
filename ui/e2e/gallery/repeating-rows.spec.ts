import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/repeating-rows");
  await page.getByRole("heading", { name: "Repeating rows", exact: true }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const rows = (page: Page, name: string) => specimen(page, name).getByRole("list").first().getByRole("listitem");

/** Pastes as a person would, without the clipboard of the machine. */
const paste = (page: Page, text: string) =>
  page.evaluate((t) => {
    const data = new DataTransfer();
    data.setData("text/plain", t);
    document.activeElement!.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  }, text);

test("a list is typed without the mouse", async ({ page }) => {
  const list = specimen(page, "Nothing yet");
  await expect(list).toContainText("No variables yet. Add the first one, or paste a list.");
  await list.getByRole("button", { name: "Add a variable" }).focus();
  await page.keyboard.press("Enter");
  await expect(list.getByLabel("Name, row 1")).toBeFocused();
  await page.keyboard.type("store region");
  await page.keyboard.press("Enter");
  await expect(list.getByLabel("Value, row 1")).toBeFocused();
  await expect(list.getByLabel("Name, row 1")).toHaveValue("STORE_REGION");
  await page.keyboard.type("north");
  await page.keyboard.press("Enter");
  await expect(list.getByLabel("Name, row 2")).toBeFocused();
  await page.keyboard.type("open hours=8");
  await expect(list.getByLabel("Name, row 2")).toHaveValue("OPEN_HOURS");
  await expect(list.getByLabel("Value, row 2")).toBeFocused();
  await expect(list.getByLabel("Value, row 2")).toHaveValue("8");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Backspace");
  await expect(rows(page, "Nothing yet")).toHaveCount(2);
  await expect(list.getByLabel("Value, row 2")).toBeFocused();
  await list.getByRole("button", { name: "Save" }).click();
  await expect(list.getByText("Saved 2")).toBeVisible();
});

test("pasted lines show what they will do before anything changes, and can be undone", async ({ page }) => {
  const list = specimen(page, "A name and a value");
  await list.getByRole("button", { name: "Add a variable" }).click();
  await paste(page, "STORE_REGION=south\nOPEN_HOURS=07:00-21:00\nDELIVERY_DAYS=mon,thu\nstore type=flagship\nnot a line");
  const sheet = page.getByRole("dialog", { name: "Add several variables" });
  await expect(sheet.getByText("2 new, 2 changed, 1 not added")).toBeVisible();
  await expect(sheet.getByRole("listitem").filter({ hasText: "STORE_REGION = south" })).toContainText("Now north");
  await expect(sheet.getByRole("listitem").filter({ hasText: "not a line" })).toContainText("Not a name and a value");
  await expect(list.getByLabel("Value, row 1")).toHaveValue("north");

  await sheet.getByRole("button", { name: "Add 2 and change 2" }).click();
  await expect(sheet).toBeHidden();
  await expect(rows(page, "A name and a value")).toHaveCount(6);
  await expect(list.getByLabel("Value, row 1")).toHaveValue("south");
  await expect(list.getByRole("button", { name: "Add several" })).toBeFocused();
  await list.getByRole("button", { name: "Undo" }).click();
  await expect(rows(page, "A name and a value")).toHaveCount(4);
  await expect(list.getByLabel("Value, row 1")).toHaveValue("north");
});

test("typed lines are not lost without a question", async ({ page }) => {
  await specimen(page, "A name and a value").getByRole("button", { name: "Add several" }).click();
  const sheet = page.getByRole("dialog", { name: "Add several variables" });
  await sheet.getByRole("textbox").fill("A=1");
  await page.keyboard.press("Escape");
  const question = page.getByRole("alertdialog", { name: "Close without adding these?" });
  await question.getByRole("button", { name: "Keep typing" }).click();
  await expect(sheet.getByRole("textbox")).toHaveValue("A=1");
});

test("a removed row comes back to its place", async ({ page }) => {
  const list = specimen(page, "A name and a value");
  await list.getByRole("button", { name: "Remove OPEN_HOURS" }).click();
  await expect(list.getByRole("button", { name: "Remove SUPPORT_EMAIL" })).toBeFocused();
  await expect(list.getByText("Removed OPEN_HOURS").last()).toBeVisible();
  await list.getByRole("button", { name: "Undo" }).click();
  await expect(list.getByLabel("Name, row 2")).toHaveValue("OPEN_HOURS");
});

test("the same name twice is marked on both rows, each naming the other", async ({ page }) => {
  const list = specimen(page, "A name and a value");
  await list.getByLabel("Name, row 4").fill("store region");
  await list.getByLabel("Name, row 4").press("Tab");
  await expect(rows(page, "A name and a value").nth(0)).toContainText("Row 4 has the same name. Change one of them, or remove one.");
  await expect(rows(page, "A name and a value").nth(3)).toContainText("Row 1 has the same name.");
  await list.getByRole("button", { name: "Remove STORE_REGION" }).last().click();
  await expect(rows(page, "A name and a value").nth(0)).not.toContainText("has the same name");
});

test("saving stops at what is wrong and goes to the first of it", async ({ page }) => {
  const list = specimen(page, "Rows that are not right");
  await expect(list.getByRole("alert")).toHaveCount(0);
  await list.getByRole("button", { name: "Save" }).click();
  await expect(list.getByText("3 rows need a change before you can save")).toBeVisible();
  await expect(list.getByLabel("Question, row 1")).toBeFocused();
  await expect(rows(page, "Rows that are not right").nth(4)).toContainText("Up to 120 characters. Take out 6.");
  await expect(list.getByText(/^Saved/)).toHaveCount(0);
  await list.getByRole("button", { name: "Go to the first" }).click();
  await expect(list.getByLabel("Question, row 1")).toBeFocused();
});

test("the order changes with buttons and with Alt and an arrow, and the cursor stays on the row", async ({ page }) => {
  const list = specimen(page, "Several settings, in order");
  await list.getByRole("button", { name: "Move down: Which store?" }).click();
  await expect(list.getByLabel("Question, row 2")).toHaveValue("Which store?");
  await expect(list.getByText("Moved to place 2 of 3")).toBeAttached();
  await expect(list.getByRole("button", { name: "Move down: Which store?" })).toBeFocused();
  await list.getByLabel("Question, row 2").focus();
  await page.keyboard.press("Alt+ArrowUp");
  await expect(list.getByLabel("Question, row 1")).toHaveValue("Which store?");
  await expect(list.getByLabel("Question, row 1")).toBeFocused();
});

test("a long list is filtered and shown in steps", async ({ page }) => {
  const list = specimen(page, "120 variables");
  await expect(rows(page, "120 variables")).toHaveCount(50);
  await list.getByRole("button", { name: "Show 50 more of 70" }).click();
  await expect(rows(page, "120 variables")).toHaveCount(100);
  await expect(list.getByLabel("Name, row 51")).toBeFocused();
  await list.getByRole("searchbox").fill("_11");
  await expect(list.getByText("10 of 120")).toBeVisible();
  await expect(rows(page, "120 variables")).toHaveCount(10);
  await expect(list.getByLabel("Name, row 110")).toHaveValue("STORE_110_REGION");
  await list.getByRole("searchbox").fill("zzyx");
  await expect(list.getByText("No variable has “zzyx”.")).toBeVisible();
  await list.getByRole("button", { name: "Show all" }).click();
  await expect(list.getByRole("searchbox")).toBeFocused();
});

test("a full list says so before anyone adds to it", async ({ page }) => {
  const list = specimen(page, "The list is full");
  await expect(list).toContainText("The list is full: it holds up to 3.");
  await expect(list.getByRole("button", { name: "Add a question" })).toHaveAttribute("aria-disabled", "true");
});
