import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Prompts (#3426 to #3429, #3451): finding one and running it in a chat,
// writing one with values, and answering a request.

const PHONE = { width: 390, height: 844 };

async function open(page: Page, path: string, heading: string) {
  await authenticate(page);
  await page.goto(`/portal${path}`);
  await expect(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible();
}

test("a prompt is found by keyboard, and the sentence that runs it is copied", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await open(page, "/prompts", "Prompts");
  await page.getByRole("searchbox").fill("complaint");
  await expect(page).toHaveURL(/q=complaint/);
  await page.getByRole("main").getByRole("link", { name: "Answer a complaint" }).press("Enter");
  await expect(page.getByRole("heading", { name: "Answer a complaint", level: 1 })).toBeVisible();
  await page.getByRole("textbox", { name: /complaint/ }).fill("The parcel was open");
  await page.getByRole("button", { name: "Copy the sentence" }).press("Enter");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("The parcel was open");
  await page.goBack();
  await expect(page).toHaveURL(/prompts\?q=complaint$/);
});

test("a value typed in the text is found at once, and its name can change everywhere", async ({ page }) => {
  await open(page, "/prompts/new", "New prompt");
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("Greeting for a guest");
  await page.getByRole("textbox", { name: "What the assistant is told" }).fill("Greet {{guest}} and say {{guest}} is welcome.");
  const values = page.getByRole("list", { name: "Values it asks for" });
  await expect(values.getByRole("group", { name: "guest" })).toBeVisible();
  await page.getByRole("button", { name: "More for guest" }).click();
  await page.getByRole("menuitem", { name: "Rename…" }).click();
  await page.getByRole("dialog").getByRole("textbox", { name: "Name" }).fill("visitor");
  await page.keyboard.press("Enter");
  await expect(values.getByRole("group", { name: "visitor" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "What the assistant is told" })).toContainText("Greet {{visitor}} and say {{visitor}} is welcome.");
  await page.getByRole("button", { name: "Create the prompt" }).click();
  await expect(page.getByRole("heading", { name: "Greeting for a guest", level: 1 })).toBeVisible();
});

test("unsaved words are there again after the page was closed", async ({ page }) => {
  await open(page, "/prompts/new", "New prompt");
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("Not saved yet");
  await page.reload();
  await expect(page.getByRole("heading", { name: "New prompt", level: 1 })).toBeVisible();
  await page.getByRole("button", { name: "Go on with it" }).click();
  await expect(page.getByRole("textbox", { name: "Name", exact: true })).toHaveValue("Not saved yet");
});

test("a file is attached and taken off again", async ({ page }) => {
  await open(page, "/prompts/prompt-013", "Answer a complaint");
  await page.getByRole("button", { name: "Attach files" }).click();
  const sheet = page.getByRole("dialog");
  await sheet.getByRole("combobox").fill("s");
  await page.getByRole("option", { disabled: false }).first().click();
  // The list stays open for more files. Escape closes it, and not the sheet.
  await page.keyboard.press("Escape");
  await sheet.getByRole("button", { name: "Attach", exact: true }).click();
  await expect(sheet).toBeHidden();
  await expect(page.getByText("1 file attached")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: "Attach files" })).toBeVisible();
});

test("on a phone an administrator refuses a request with a reason, and the next one opens", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "/admin/prompts?show=requests", "Prompts");
  await page.getByRole("link", { name: "Questions for a new supplier" }).click();
  const request = page.getByRole("dialog");
  await expect(request.getByText("Buying uses it every week.")).toBeVisible();
  await request.getByRole("button", { name: "Refuse…" }).click();
  await page.getByRole("textbox", { name: /Reason/ }).fill("Add where the answers go.");
  await page.getByRole("button", { name: "Refuse it" }).click();
  await expect(page.getByText(/is refused\. This is the next request/)).toBeVisible();
  await expect(page.getByRole("dialog").getByRole("heading", { name: "Compare two weeks" })).toBeVisible();
});

test("on a phone the frame stays where it is when the end of a long form is reached", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "/prompts/prompt-013/edit", "Edit “Answer a complaint”");
  const top = () => page.getByRole("main").evaluate((main) => main.getBoundingClientRect().top);
  const before = await top();
  await page.getByRole("main").locator("form").evaluate((form) => { form.lastElementChild?.scrollIntoView({ block: "center" }); });
  expect(await top()).toBe(before);
});
