import { expect, test, type Page } from "@playwright/test";

const part = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);

test.beforeEach(({ page }) => page.goto("/portal/gallery/documents"));

test("the way from a mistake to its line shows the line and moves the cursor to the text", async ({ page }) => {
  await part(page, "A run").getByRole("button", { name: "Go to line 9" }).click();
  const code = page.getByRole("group", { name: "Source, text" });
  await expect(code).toBeFocused();
  await expect(code.getByText("raise ValueError")).toBeInViewport();
});

test("a long text starts with 14 lines, and the rest is a press away", async ({ page }) => {
  const code = page.getByRole("group", { name: "Source, text" });
  await expect(code.getByText("for r in rows:")).toBeVisible();
  await expect(code.getByText("return out", { exact: false })).toHaveCount(0);
  await part(page, "A run").getByRole("button", { name: "Show all 24 lines" }).click();
  await expect(code.getByText("return out", { exact: false })).toBeVisible();
  await expect(part(page, "A run").getByRole("button", { name: "Show fewer" })).toBeFocused();
});

test("Find reaches a line that is not shown, goes on with Enter, and gives the cursor back", async ({ page }) => {
  const many = part(page, "Many");
  const find = many.getByRole("button", { name: "Find", exact: true }).first();
  await find.click();
  await page.keyboard.type("till number");
  await expect(many.getByText("1 of 1")).toBeVisible();
  await expect(many.getByText("no till number")).toBeInViewport();
  const field = page.getByRole("searchbox", { name: /^Search / });
  await field.fill("Store 001");
  await expect(many.getByText("1 of 244")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(many.getByText("2 of 244")).toBeVisible();
  await page.keyboard.press("Shift+Enter");
  await page.keyboard.press("Shift+Enter");
  await expect(many.getByText("244 of 244")).toBeVisible();
  await field.fill("nowhere");
  await expect(many.getByText("Not found")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(field).toHaveCount(0);
  await expect(find).toBeFocused();
});

test("Open in full shows all of it, and Back returns to the button", async ({ page }) => {
  const open = part(page, "A run").getByRole("button", { name: "Open full screen" });
  await open.click();
  const full = page.getByRole("dialog", { name: "Source" });
  await expect(full.getByText('return {"stores"')).toBeVisible();
  await full.getByRole("button", { name: "Exit full screen" }).click();
  await expect(full).toHaveCount(0);
  await expect(open).toBeFocused();
});

test("finding a name opens the groups that hold it", async ({ page }) => {
  const event = part(page, "An event");
  await expect(event.getByText("north")).toHaveCount(0);
  await event.getByRole("button", { name: "Find", exact: true }).click();
  await page.keyboard.type("region");
  await expect(event.getByText("north")).toBeVisible();
  await expect(event.getByText("connection")).toHaveCount(0);
  await expect(event.getByText("1 of 1")).toBeVisible();
});

test("List and Text show the same answer, and keep the cursor", async ({ page }) => {
  const event = part(page, "An event");
  await event.getByText("Text", { exact: true }).click();
  await expect(event.getByText('"tool": "Ask the warehouse"')).toBeVisible();
  await expect(event.getByRole("radio", { name: "Text" })).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(event.getByRole("button", { name: /arguments/ })).toBeVisible();
  await expect(event.getByRole("radio", { name: "List" })).toBeFocused();
});

test("the changes are stepped through one by one, and round again", async ({ page }) => {
  const query = part(page, "Changed code");
  await expect(query.getByText("3 lines added, 3 removed")).toBeVisible();
  const next = query.getByRole("button", { name: "Next change" });
  for (const said of ["1 of 3 changes", "2 of 3 changes", "3 of 3 changes", "1 of 3 changes"]) {
    await next.click();
    await expect(query.getByText(said)).toBeVisible();
  }
  await query.getByRole("button", { name: "Previous change" }).click();
  await expect(query.getByText("3 of 3 changes")).toBeVisible();
});

test("lines that stay the same unfold, and the cursor stays in the code", async ({ page }) => {
  const query = page.getByRole("group", { name: "A long query, changes" });
  await query.getByRole("button", { name: "Show 37 lines that are unchanged" }).click();
  await expect(query.getByText("max(column_5) as column_5,")).toBeVisible();
  await expect(query).toBeFocused();
});

test("a description is changed in its place, and leaving asks first", async ({ page }) => {
  const text = part(page, "A description");
  const change = text.getByRole("button", { name: /^(Edit|Add text): Description$/ });
  await change.click();
  const field = text.getByRole("textbox", { name: "Description" });
  await expect(field).toBeFocused();
  await field.fill("Shorter.");
  await page.keyboard.press("Escape");
  const question = page.getByRole("dialog", { name: "Discard changes to description?" });
  await question.getByRole("button", { name: "Keep editing" }).click();
  await expect(field).toHaveValue("Shorter.");
  await field.press("ControlOrMeta+Enter");
  await expect(text.getByText("Shorter.")).toBeVisible();
  await expect(change).toBeFocused();
});

test("a text that could not be saved is still there, and can be sent again", async ({ page }) => {
  const text = part(page, "Saving fails");
  await text.getByRole("button", { name: /^(Edit|Add text): Description$/ }).click();
  await text.getByRole("textbox").fill("Mine.");
  await text.getByRole("button", { name: "Save" }).click();
  await expect(text.getByRole("alert")).toContainText("Your changes could not be saved");
  await expect(text.getByRole("textbox")).toHaveValue("Mine.");
  await expect(text.getByRole("button", { name: "Try again" })).toBeVisible();
});

test("when someone else saved first, their change is shown and the reader chooses", async ({ page }) => {
  const text = part(page, "This project was changed");
  await text.getByRole("button", { name: /^(Edit|Add text): Description$/ }).click();
  await text.getByRole("textbox").fill("Mine.");
  await text.getByRole("button", { name: "Save" }).click();
  await expect(text.getByText("Jordan Lee saved another text a minute ago")).toBeVisible();
  await expect(text.locator("ins", { hasText: "and the web shop" })).toBeVisible();
  await text.getByRole("button", { name: "Use my version" }).click();
  await expect(text.getByText("Mine.")).toBeVisible();
});

test("a refused copy gives the text, selected", async ({ page }) => {
  await page.evaluate(() => { navigator.clipboard.writeText = () => Promise.reject(new Error("refused")); });
  await page.getByRole("button", { name: "Copy: Address" }).click();
  await expect(page.getByText("The text could not be copied automatically. It is selected, so you can copy it manually.")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Address, to copy" })).toBeFocused();
});
