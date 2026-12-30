import { expect, test, type Page } from "@playwright/test";

// #2908: a thread's lifecycle in the portal. test/acceptance/issue_2908_test.go
// runs each case as the person it names and checks the result through the
// platform.
//
// THREAD_BASE_URL is the portal's origin and THREAD_API_KEY the key of the
// person the case is run as. THREAD_ASSET is the asset, THREAD_ID the thread,
// THREAD_BODY its first message, THREAD_AUTHOR its author's address and
// THREAD_UNSHARED an asset shared with nobody.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2908_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("THREAD_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

/** openAssetFeedback opens the asset's feedback panel, where its threads are listed. */
async function openAssetFeedback(page: Page): Promise<void> {
  await page.goto(`/portal/assets/${env("THREAD_ASSET")}`);
  await page.getByRole("button", { name: /^Feedback/ }).click();
  await expect(page.getByTestId("feedback-panel")).toBeVisible();
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the owner asks the author to validate from the thread", async ({ page }) => {
  await openAssetFeedback(page);
  const panel = page.getByTestId("feedback-panel");
  // The panel opens on Open; the thread is resolved.
  await panel.getByText(/^Closed/).click();
  await panel.getByRole("button", { name: new RegExp(env("THREAD_BODY")) }).click();
  const asked = page.waitForResponse(
    (r) => r.url().endsWith(`/api/v1/portal/threads/${env("THREAD_ID")}/validation-request`) && r.ok(),
  );
  await page.getByRole("button", { name: "More actions for this thread" }).click();
  await page.getByRole("menuitem", { name: /^Request confirmation/ }).click();
  await asked;
  await expect(page.getByTestId("validation-waiting")).toContainText(/^Waiting for .+ to confirm that it is resolved/);
});

test("the author says from the Inbox that it is fixed", async ({ page }) => {
  await page.goto("/portal/feedback#waiting");
  const row = page.locator(`[id="validation-${env("THREAD_ID")}"]`);
  await row.getByRole("button", { name: "Yes, fixed" }).click();
  await expect(row.getByRole("status")).toBeVisible();
});

test("the sign-off shows where the asset's threads are listed", async ({ page }) => {
  await openAssetFeedback(page);
  const panel = page.getByTestId("feedback-panel");
  await expect(panel.getByText("2 of 5 people have approved this.")).toBeVisible();
  await expect(panel.getByText("Counts one approval per person, from the owner and the 4 people it is shared with.", { exact: false })).toBeVisible();
  // An item shared with nobody has no sign-off: its owner alone is not one.
  await page.goto(`/portal/assets/${env("THREAD_UNSHARED")}`);
  await page.getByRole("button", { name: /^Feedback/ }).click();
  await expect(page.getByTestId("feedback-panel")).toBeVisible();
  await expect(page.getByTestId("feedback-panel").getByText(/people have approved this/)).toHaveCount(0);
});

test("a knowledge page's thread is in Recent", async ({ page }) => {
  await page.goto("/portal/feedback#recent");
  const row = page.getByRole("listitem").filter({ hasText: env("THREAD_BODY") });
  await row.getByRole("link").click();
  await expect(page.getByRole("dialog").getByRole("link", { name: "Open page", exact: true })).toBeVisible();
});

test("a person on the General feedback list resolves a General thread", async ({ page }) => {
  await page.goto(`/portal/feedback#thread-${env("THREAD_ID")}`);
  await expect(page.getByTestId("general-list-note")).toBeVisible();
  const changed = page.waitForResponse(
    (r) => r.url().endsWith(`/api/v1/portal/threads/${env("THREAD_ID")}`) && r.request().method() === "PATCH" && r.ok(),
  );
  await page.getByRole("button", { name: "Status: Open" }).click();
  await page.getByRole("menuitem", { name: /^Resolved/ }).click();
  await changed;
  await expect(page.getByRole("button", { name: "Status: Resolved" })).toBeVisible();
});
