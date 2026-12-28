import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Activity, Sessions and Calls (#3310 to #3314) in the assembled portal: the
// ways between them, that Back returns to a list as it was, and that what is
// decided about a call reaches the server and can be taken back.

const h1 = (page: Page, name: string | RegExp) => page.getByRole("heading", { level: 1, name });
const rows = (page: Page) => page.locator("main table tbody a");

async function open(page: Page, path: string): Promise<void> {
  await authenticate(page);
  await page.goto(`/portal${path}`);
}

test("each part of Activity has its own address, and a number leads to the calls behind it", async ({ page }) => {
  await open(page, "/activity?at=30d");
  await page.getByRole("link", { name: /, show Failed$/ }).click();
  await expect(page).toHaveURL(/\/portal\/activity\/calls\?.*f\.result=failed/);
  await expect(page.getByRole("tab", { name: "Calls" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("Result: failed")).toBeVisible();
  await page.getByRole("tab", { name: "Sessions" }).click();
  await expect(page).toHaveURL(/\/portal\/activity\/sessions$/);
});

test("the reader's own lists have no column for the person", async ({ page }) => {
  await open(page, "/activity/calls");
  await rows(page).first().waitFor();
  await expect(page.getByRole("columnheader", { name: "Person" })).toHaveCount(0);
  await page.goto("/portal/admin/calls");
  await expect(page.getByRole("columnheader", { name: "Person" })).toBeVisible();
});

test("a step of a session opens beside the others, and Back closes it and returns to the list", async ({ page }) => {
  await open(page, "/activity/sessions?f.failed=yes");
  // A long name is drawn in two parts, which innerText reads as two lines.
  const name = (await rows(page).first().textContent())!;
  await rows(page).first().click();
  await expect(h1(page, name)).toBeVisible();
  await rows(page).first().click();
  const step = page.getByRole("dialog");
  await expect(step.getByRole("heading", { name: "Request" })).toBeVisible();
  await step.getByRole("button", { name: /^Next/ }).click();
  await expect(step.getByText(/^2 of/)).toBeVisible();
  // Running it again is for an administrator, in the pages of Administration.
  await expect(step.getByRole("link", { name: /Open in “Try it”/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(step).toBeHidden();
  await page.getByRole("main").getByRole("button", { name: "Sessions" }).or(page.getByRole("main").getByRole("link", { name: "Sessions" })).first().click();
  await expect(page).toHaveURL(/\/portal\/activity\/sessions\?f\.failed=yes/);
});

test("a session or a call that is not the reader's is not there", async ({ page }) => {
  await open(page, "/activity/sessions/dps_not_mine");
  await expect(page.getByText("Session not found")).toBeVisible();
  await page.goto("/portal/activity/calls/nope");
  await page.getByRole("button", { name: "Go to Calls" }).click();
  await expect(page).toHaveURL(/\/portal\/activity\/calls$/);
});

test("an administrator goes through what waits for review, and takes an answer back", async ({ page }) => {
  await open(page, "/admin/calls?f.review=waiting&sort=-reuse");
  await rows(page).first().click();
  await expect(page.getByText(/^1 of \d+ waiting for review$/)).toBeVisible();
  await page.getByRole("button", { name: "Publish…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Publish", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Published" })).toBeFocused();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Publish this call?" })).toBeVisible();

  await page.getByRole("button", { name: "Decline…" }).click();
  await page.getByRole("dialog").getByRole("textbox").fill("It counts returns twice.");
  await page.getByRole("dialog").getByRole("button", { name: "Decline", exact: true }).click();
  await expect(page.getByText("It counts returns twice.")).toBeVisible();
  await page.getByRole("button", { name: "Next call to review" }).click();
  await expect(page.getByRole("button", { name: "Publish…" })).toBeVisible();
});

test("a request is published from the list with what it sent, or without", async ({ page }) => {
  await open(page, "/admin/calls?f.review=waiting&f.kind=api");
  await page.getByRole("button", { name: /^Actions for/ }).first().click();
  await page.getByRole("menuitem", { name: "Publish…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("Everyone who can use this API will see these values.")).toBeVisible();
  await expect(dialog.getByRole("region", { name: "Request values" })).toContainText("id: ");
  await dialog.getByRole("checkbox", { name: /^Do not publish these values/ }).check();
  await expect(dialog.getByText("These values are not published.")).toBeVisible();
  const sent = page.waitForRequest((r) => r.url().endsWith("/promote"));
  await dialog.getByRole("button", { name: "Publish", exact: true }).click();
  expect((await sent).postDataJSON()).toEqual({ with_values: false });
});

test("on a phone the lists are rows, and nothing is wider than the screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ["/activity", "/activity/sessions", "/activity/calls", "/admin/calls?f.review=waiting"]) {
    await open(page, path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.waitForLoadState("networkidle");
    await expect(page.locator("main table:visible")).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1);
  }
});
