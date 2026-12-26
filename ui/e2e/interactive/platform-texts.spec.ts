import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The two texts that assistants read first (#3445, #3446), in the real editor.

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(`/portal/admin/${path}`);
}

test("a text is written and saved by keyboard, and undone", async ({ page }) => {
  await open(page, "description");
  const field = page.getByRole("textbox", { name: "Description" });
  await field.focus();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.type("Sales of all stores since 2021.");
  await expect(page.getByText("Not saved", { exact: true })).toBeVisible();
  await page.keyboard.press("ControlOrMeta+s");
  await expect(page.getByText("Text saved. Assistants use it from their next conversation.")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(field).toContainText("ACME Corp Retail Data Platform");
});

test("leaving with a text that is not saved asks", async ({ page }) => {
  await open(page, "agent-instructions");
  const field = page.getByRole("textbox", { name: "Instructions" });
  await field.click();
  await page.keyboard.type("Half a rule. ");
  await page.getByRole("link", { name: "Open Description" }).click();
  await page.getByRole("dialog").getByRole("button", { name: /Stay|Keep/ }).click();
  await expect(field).toContainText("Half a rule.");
  await expect(page).toHaveURL(/agent-instructions$/);
});

test("Save stays in view under a long text on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "agent-instructions");
  await page.getByRole("textbox", { name: "Instructions" }).fill("Use trino_explain first. ".repeat(80));
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeInViewport();
  await expect(page.getByText("This text contains a tool that does not exist")).toBeAttached();
});
