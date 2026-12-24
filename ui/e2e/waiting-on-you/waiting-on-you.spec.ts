import { expect, test, type Page } from "@playwright/test";

// #2907: Waiting on you, as the person each case is run as.
// test/acceptance/issue_2907_test.go runs each case and checks the result
// through the platform.
//
// WAIT_BASE_URL is the portal's origin and WAIT_API_KEY the key of the person
// the case is run as. WAIT_COUNT is how many things wait on them, WAIT_THREAD
// a thread, WAIT_AUTHOR its author, WAIT_REPLY a reply to send, WAIT_REQUEST
// an access request, WAIT_APPROVAL an approval request, WAIT_LINK the link an
// email carried, WAIT_TITLE a Home entry's title and WAIT_BODY a thread's
// first message.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2907_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("WAIT_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(key).toHaveCount(0);
}

/** waitingList is the Inbox's Waiting on you list. */
async function openWaiting(page: Page) {
  await page.goto("/portal/feedback#waiting");
  const list = page.getByRole("list", { name: "Waiting on you" });
  await expect(list).toBeVisible();
  return list;
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("every source is listed and counted once", async ({ page }) => {
  const count = env("WAIT_COUNT");
  await page.goto("/portal/");
  const home = page.getByRole("region", { name: "Waiting on you" });
  await expect(home.getByRole("heading", { name: /Waiting on you/ })).toContainText(count);
  await expect(home.getByRole("listitem")).toHaveCount(Number(count));
  // The rail's Inbox carries the count, read as words (#3261); Home's own
  // "Inbox" link does not.
  const needs = count === "1" ? "1 item needs you" : `${count} items need you`;
  await expect(page.getByRole("button", { name: new RegExp(`^Inbox ?, ${needs}$`) })).toBeVisible();

  const list = await openWaiting(page);
  await expect(page.getByRole("tab", { name: /Waiting on you/ }).getByLabel(`${count} waiting`)).toBeVisible();
  await expect(list.locator('[data-testid^="waiting-"]')).toHaveCount(Number(count));
  for (const kind of ["Feedback", "Mention", "Access request", "Approval"]) {
    await expect(list.getByText(kind, { exact: true })).toBeVisible();
  }
});

test("the owner replies to a thread and resolves it in place", async ({ page }) => {
  const list = await openWaiting(page);
  const row = list.getByTestId(`waiting-feedback-${env("WAIT_THREAD")}`);
  await row.getByRole("button", { name: "Reply", exact: true }).click();
  await row.getByRole("textbox", { name: `Reply to ${env("WAIT_AUTHOR")}` }).fill(env("WAIT_REPLY"));
  await row.getByRole("button", { name: "Send", exact: true }).click();
  await expect(row.getByText("Reply sent.")).toBeVisible();
  await row.getByRole("button", { name: "Status: Open" }).click();
  await page.getByRole("menuitem", { name: /^Resolved/ }).click();
  await expect(row.getByRole("status")).toContainText("Resolved.");
  await expect(page).toHaveURL(/\/portal\/feedback#waiting$/);
});

test("the owner approves an access request in place", async ({ page }) => {
  const list = await openWaiting(page);
  const row = list.getByTestId(`waiting-access_request-${env("WAIT_REQUEST")}`);
  await row.getByRole("button", { name: "Approve as viewer" }).click();
  await expect(row.getByRole("status")).toContainText("Approved as viewer.");
});

test("a named approver decides the request the email links to", async ({ page }) => {
  const list = await openWaiting(page);
  await expect(list.getByTestId(`waiting-approval-${env("WAIT_APPROVAL")}`)).toBeVisible();
  await expect(list.locator('[data-testid^="waiting-feedback-"]')).toHaveCount(0);

  await page.goto(env("WAIT_LINK"));
  const card = page.getByTestId(`approval-${env("WAIT_APPROVAL")}`);
  await expect(card).toBeVisible();
  await card.getByRole("button", { name: "Approve", exact: true }).click();
  await expect(card).toContainText("Approved");
});

test("an access request reaches an owner without Feedback", async ({ page }) => {
  const list = await openWaiting(page);
  await expect(list.getByTestId(`waiting-access_request-${env("WAIT_REQUEST")}`)).toBeVisible();
});

test("Home opens a knowledge page's thread", async ({ page }) => {
  await page.goto("/portal/");
  const home = page.getByRole("region", { name: "Waiting on you" });
  await home.getByRole("button", { name: new RegExp(env("WAIT_TITLE").replace(/[.*+?^${}()|[\]\\]/g, "\\$&")) }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/feedback#thread-${env("WAIT_THREAD")}$`));
  await expect(page.getByText(env("WAIT_BODY")).first()).toBeVisible();
});

test("a declined approval request reads Declined", async ({ page }) => {
  await page.goto(`/portal/approvals/${env("WAIT_APPROVAL")}`);
  await expect(page.getByTestId(`approval-${env("WAIT_APPROVAL")}`)).toContainText("Declined");
  await page.goto("/portal/approvals");
  await page.locator("#approval-status").selectOption({ label: "Declined" });
  await expect(page.getByTestId(`approval-${env("WAIT_APPROVAL")}`)).toContainText("Declined");
});

test("declining an access request reads Declined", async ({ page }) => {
  const list = await openWaiting(page);
  const row = list.getByTestId(`waiting-access_request-${env("WAIT_REQUEST")}`);
  await row.getByRole("button", { name: "Decline", exact: true }).click();
  await expect(row.getByRole("status")).toContainText("Declined.");
  await expect(row.getByText("Declined", { exact: true })).toBeVisible();
});
