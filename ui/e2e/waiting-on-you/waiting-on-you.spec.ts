import { expect, test, type Page } from "@playwright/test";

// #2907, #3306: what waits for a person in their Inbox, as the person each case is run as.
// test/acceptance/issue_2907_test.go runs each case and checks the result
// through the platform.
//
// WAIT_BASE_URL is the portal's origin and WAIT_API_KEY the key of the person
// the case is run as. WAIT_COUNT is how many things wait on them, WAIT_THREAD
// a thread, WAIT_AUTHOR its author, WAIT_REPLY a reply to send, WAIT_REQUEST
// an access request, WAIT_APPROVAL an approval request, WAIT_LINK the link an
// email carried and WAIT_BODY a thread's first message.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2907_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("WAIT_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

/** The Inbox's list of what waits for the reader. */
async function openWaiting(page: Page) {
  await page.goto("/portal/feedback#waiting");
  const list = page.getByRole("list", { name: "Waiting for you" });
  await expect(list).toBeVisible();
  return list;
}

/** One row of it, by its kind and what it is about. */
const rowOf = (page: Page, kind: string, id: string) => page.locator(`[id="${kind}-${id}"]`);

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("every source is listed and counted once", async ({ page }) => {
  const count = env("WAIT_COUNT");
  await page.goto("/portal/");
  const home = page.getByRole("region", { name: "Waiting for you" });
  await expect(home.getByRole("heading", { name: /Waiting for you/ })).toContainText(count);
  await expect(home.getByRole("listitem")).toHaveCount(Number(count));
  // The bar's Inbox carries the count, read as words (#3261); Home's own link to it does not.
  const needs = count === "1" ? "1 item needs your attention" : `${count} items need your attention`;
  await expect(page.getByRole("button", { name: new RegExp(`^Inbox ?, ${needs}$`) })).toBeVisible();

  const list = await openWaiting(page);
  await expect(page.getByRole("tab", { name: new RegExp(`Waiting for you ?${count}$`) })).toBeVisible();
  await expect(list.locator("> li")).toHaveCount(Number(count));
  for (const kind of ["Feedback", "Mention", "Access request", "Approval"]) {
    await expect(list.getByText(kind, { exact: true })).toBeVisible();
  }
});

test("the owner replies to a thread and resolves it in place", async ({ page }) => {
  await openWaiting(page);
  const row = rowOf(page, "feedback", env("WAIT_THREAD"));
  await row.getByRole("button", { name: "Answer", exact: true }).click();
  await row.getByRole("textbox").fill(env("WAIT_REPLY"));
  await row.getByRole("button", { name: "Send", exact: true }).click();
  await expect(row.getByRole("textbox")).toHaveCount(0);
  await row.getByRole("button", { name: "Status: Open" }).click();
  await page.getByRole("menuitem", { name: /^Resolved/ }).click();
  await expect(row.getByRole("status")).toContainText("Status changed to Resolved.");
  await expect(page).toHaveURL(/\/portal\/feedback#waiting$/);
});

test("the owner approves an access request in place", async ({ page }) => {
  await openWaiting(page);
  const row = rowOf(page, "access_request", env("WAIT_REQUEST"));
  await row.getByRole("button", { name: "Allow viewing" }).click();
  await expect(row.getByRole("status")).toContainText("can now view it and was notified.");
});

test("a named approver decides the request the email links to", async ({ page }) => {
  const list = await openWaiting(page);
  await expect(rowOf(page, "approval", env("WAIT_APPROVAL"))).toBeVisible();
  await expect(list.locator('[id^="feedback-"]')).toHaveCount(0);

  await page.goto(env("WAIT_LINK"));
  await page.getByRole("button", { name: "Approve…" }).first().click();
  await page.getByRole("dialog").getByRole("button", { name: /^Approve/ }).click();
  await expect(page.getByRole("main").getByText("Approved", { exact: true }).first()).toBeVisible();
});

test("an access request reaches an owner without Feedback", async ({ page }) => {
  await openWaiting(page);
  await expect(rowOf(page, "access_request", env("WAIT_REQUEST"))).toBeVisible();
});

test("Home opens a knowledge page's thread", async ({ page }) => {
  await page.goto("/portal/");
  const home = page.getByRole("region", { name: "Waiting for you" });
  await home.getByRole("listitem").getByRole("link", { name: /Mention/ }).first().click();
  await expect(page).toHaveURL(/\/portal\/feedback\?open=mention-.+#waiting$/);
  await expect(page.getByText(env("WAIT_BODY")).first()).toBeVisible();
});

test("a declined approval request reads Declined", async ({ page }) => {
  await page.goto(`/portal/approvals/${env("WAIT_APPROVAL")}`);
  await expect(page.getByRole("main").getByText("Declined", { exact: true }).first()).toBeVisible();
  await page.goto("/portal/approvals?f.status=denied#all");
  await expect(page.locator(`a[href*="/approvals/${env("WAIT_APPROVAL")}"]`).first()).toBeVisible();
});

test("declining an access request reads Declined", async ({ page }) => {
  await openWaiting(page);
  const row = rowOf(page, "access_request", env("WAIT_REQUEST"));
  await row.getByRole("button", { name: "Decline…", exact: true }).click();
  await row.getByRole("button", { name: "Decline", exact: true }).click();
  await expect(row.getByRole("status")).toContainText(/^Declined\. .+ was notified/);
});
