import { expect, test, type Page } from "@playwright/test";

// #2906: what marks a notification read in the Inbox. test/acceptance/
// issue_2906_test.go opens two threads on an asset the signed-in person owns,
// so each reaches their Inbox unread, and reads the Inbox after each case.
//
// INBOX_BASE_URL is the portal's origin, INBOX_API_KEY the owner's key,
// INBOX_LINK the path and fragment the first thread's email links to,
// INBOX_FIRST a phrase of the first thread's message, INBOX_ASSET the asset's
// id, INBOX_SECOND a phrase of the second thread's message and INBOX_SECOND_ID
// that thread's id.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2906_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("INBOX_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
}

/** markedRead resolves when the portal reports opening the thread to the Inbox. */
function markedRead(page: Page, threadId: string) {
  return page.waitForResponse(
    (r) =>
      r.url().endsWith("/api/v1/portal/notifications/read") &&
      r.request().method() === "POST" &&
      r.ok() &&
      (r.request().postDataJSON() as { item_id?: string } | null)?.item_id === threadId,
  );
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the email's link opens the thread it is about", async ({ page }) => {
  const link = env("INBOX_LINK");
  const read = markedRead(page, link.slice(link.indexOf("#thread-") + "#thread-".length));
  await page.goto(link);
  const panel = page.getByTestId("feedback-panel");
  await expect(panel).toBeVisible();
  await expect(panel.getByText(env("INBOX_FIRST")).first()).toBeVisible();
  await read;
});

test("opening a thread from the item's feedback list", async ({ page }) => {
  await page.goto(`/portal/assets/${env("INBOX_ASSET")}`);
  await page.getByRole("button", { name: /^Feedback/ }).first().click();
  const panel = page.getByTestId("feedback-panel");
  await expect(panel).toBeVisible();
  const read = markedRead(page, env("INBOX_SECOND_ID"));
  await panel.getByRole("button", { name: new RegExp(env("INBOX_SECOND")) }).click();
  await read;
});
