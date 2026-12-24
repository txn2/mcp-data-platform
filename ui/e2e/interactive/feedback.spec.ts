import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";
import { portalNavItems } from "../../src/components/layout/nav/navItems";

// Interactive coverage for the feedback thread UI. Runs against MSW with seeded
// threads on ast-001 (asset) and a standalone channel. Exercises: opening the
// per-asset drawer, creating a thread (asserting the POST), replying, changing
// status, and the standalone channel page.

// The asset-viewer toolbar Feedback button (scoped to main so it never matches
// an entry of the bar).
function toolbarFeedback(page: Page) {
  return page.getByRole("main").getByRole("button", { name: /Feedback/ }).first();
}

async function openAssetFeedback(page: Page): Promise<void> {
  await authenticate(page);
  await page.goto("/portal/assets/ast-001");
  await toolbarFeedback(page).click();
  await expect(page.getByRole("heading", { name: "Feedback", exact: true })).toBeVisible();
}

test.describe("Feedback panel", () => {
  test("opens the drawer and lists seeded threads", async ({ page }) => {
    await openAssetFeedback(page);
    await expect(page.getByText("We don't use that term")).toBeVisible();
  });

  test("creates a new thread", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Add feedback" })).toBeVisible();

    await page.getByPlaceholder("Write your feedback").fill("The y-axis label is misspelled.");

    const [resp] = await Promise.all([
      page.waitForResponse(
        (r) => r.url().includes("/threads") && r.request().method() === "POST",
      ),
      page.getByRole("button", { name: "Post", exact: true }).click(),
    ]);
    expect(resp.status()).toBe(201);

    // Lands on the new thread's detail with the posted message in the timeline.
    await expect(page.getByText("The y-axis label is misspelled.")).toBeVisible();
  });

  // #2513: a thread takes no title, lists by its first message, and the
  // composer is at least four rows, grows with its text and sends on
  // Cmd/Ctrl+Enter while Enter is a new line.
  test("starts a thread with no title field and sends it with Ctrl+Enter", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Add feedback" })).toBeVisible();
    await expect(page.getByLabel(/Title/)).toHaveCount(0);

    const message = page.getByRole("textbox", { name: "Message" });
    await expect(message).toHaveAttribute("rows", "4");
    const before = (await message.boundingBox())!.height;
    await message.fill("The legend hides the last series.\nIt overlaps the plot.\nSee the bottom-right corner.\nOn every width.\nAnd on print.");
    await expect.poll(async () => (await message.boundingBox())!.height).toBeGreaterThan(before);
    await message.press("Enter");
    await expect(message).toHaveValue(/\n$/);

    const [resp] = await Promise.all([
      page.waitForResponse((r) => r.url().includes("/threads") && r.request().method() === "POST"),
      message.press("Control+Enter"),
    ]);
    expect(resp.status()).toBe(201);
    expect(resp.request().postDataJSON()).not.toHaveProperty("title");

    await page.getByRole("button", { name: "Back to the list" }).click();
    await expect(page.getByText("The legend hides the last series.")).toBeVisible();
  });

  test("opens a thread, replies, and changes status", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByText("We don't use that term").click();

    // Timeline of the seeded correction is visible.
    await expect(page.getByText(/active practitioners/)).toBeVisible();

    await page.getByPlaceholder("Reply").fill("Fixed in section 2 as well.");
    await Promise.all([
      page.waitForResponse(
        (r) => r.url().includes("/events") && r.request().method() === "POST",
      ),
      page.getByRole("button", { name: "Reply", exact: true }).click(),
    ]);
    await expect(page.getByText("Fixed in section 2 as well.")).toBeVisible();

    // Moderator status control in the header (#2532): a menu where each
    // status says what it means.
    await page.getByRole("button", { name: /^Status: / }).click();
    await expect(page.getByText("Done. No more reminders")).toBeVisible();
    await Promise.all([
      page.waitForResponse(
        (r) => r.url().includes("/threads/") && r.request().method() === "PATCH",
      ),
      page.getByRole("menuitem", { name: /^Seen/ }).click(),
    ]);
    // The change is a line, not a message card, and carries its Undo.
    const line = page.locator('[data-testid^="timeline-line-"]', { hasText: "set this to Seen" });
    await expect(line).toBeVisible();
    await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/undo") && r.request().method() === "POST"),
      line.getByRole("button", { name: "Undo" }).click(),
    ]);
    await expect(line).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^Status: / })).not.toHaveAccessibleName("Status: Seen");
  });

  // The reply box is one line until something is written (#3299), then has its
  // formatting, and grows with its text.
  test("the reply box grows from one line, with its formatting, once something is written", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByText("We don't use that term").click();
    const box = page.getByRole("textbox", { name: "Reply" });
    const before = (await box.boundingBox())!.height;
    expect(before).toBeLessThanOrEqual(48);
    await expect(page.getByRole("button", { name: "Bold" })).toHaveCount(0);
    await box.fill("One.\nTwo.\nThree.\nFour.\nFive.");
    await expect.poll(async () => (await box.boundingBox())!.height).toBeGreaterThan(before * 2);
    await expect(page.getByRole("button", { name: "Bold" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Reply and resolve" })).toBeVisible();
  });
});

// The Inbox (#617, renamed from Feedback by #1798): full-width, opening on
// Waiting on you (#2907), with the Recent activity feed and the General
// standalone channel under tabs.
test.describe("Inbox page", () => {
  test("Recent tab lists activity across my items", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback#recent");
    await expect(page.getByTestId("about-this-page")).toContainText(
      portalNavItems.find((i) => i.path === "/feedback")!.purpose,
    );
    // Recent's rows carry the target's display label and the thread's title,
    // or for a thread without one its first message (#2513).
    await expect(page.getByText("Q4 Revenue Dashboard").first()).toBeVisible();
    await expect(page.getByText("We don't use that term")).toBeVisible();
    await expect(page.getByText("A glossary up front would help new readers.")).toBeVisible();
  });

  test("opens a thread in the slide-over with a link back to the item", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback#recent");
    await page.getByText("We don't use that term").click();
    await expect(page.getByRole("button", { name: /Go to asset/i })).toBeVisible();
  });

  test("navigates to the target item from the activity row", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback#recent");
    await page.getByText("A glossary up front would help new readers.").click();
    await page.getByRole("button", { name: /Go to collection/i }).click();
    await expect(page).toHaveURL(/\/collections\/col-001/);
  });

  test("General tab shows the standalone channel", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback");
    await page.getByRole("tab", { name: /General/ }).click();
    await expect(page.getByText("The Monday refresh landed Tuesday again this week.")).toBeVisible();
  });

  // What needs the reader is one list, not a second tab strip under the
  // Inbox's own (#1798, #2907): each entry says what kind it is.
  test("Waiting on you lists feedback and mentions in one list", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback");

    const list = page.getByRole("list", { name: "Waiting on you" });
    await expect(list.getByText("Feedback", { exact: true }).first()).toBeVisible();
    await expect(list.getByText("Mention", { exact: true }).first()).toBeVisible();
    // One tab strip on the page: the Inbox's own.
    await expect(page.getByRole("tablist")).toHaveCount(1);
  });

  test("New feedback button posts to the General channel", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback");
    await page.getByRole("button", { name: /New feedback/ }).click();
    await expect(page.getByText(/Posting to the General channel/)).toBeVisible();

    await page.getByPlaceholder("Write your feedback").fill("Please add a data dictionary.");
    const [resp] = await Promise.all([
      page.waitForResponse((r) => r.url().includes("/threads") && r.request().method() === "POST"),
      page.getByRole("button", { name: "Post", exact: true }).click(),
    ]);
    expect(resp.status()).toBe(201);
    // Lands on the General tab with the posted thread open in the slide-over;
    // the list behind it shows the thread by the same first line (#2513).
    await expect(page.getByTestId("comment-body").getByText("Please add a data dictionary.")).toBeVisible();
  });
});

// @-mention tagging (#627): the composer's audience-scoped type-ahead, the
// chip a stored mention renders as, and the mentions inbox.
test.describe("Mentions", () => {
  test("type-ahead offers the audience and inserts a mention token", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByRole("button", { name: "Add", exact: true }).click();

    const message = page.getByPlaceholder("Write your feedback");
    await message.fill("cc @marcus");
    await expect(page.getByRole("listbox", { name: "People" })).toBeVisible();
    await page.getByRole("option", { name: /Marcus Johnson/ }).click();

    await expect(message).toHaveValue("cc @marcus.johnson(example.com) ");
    await expect(page.getByText(/Notifying marcus\.johnson@example\.com/)).toBeVisible();
  });

  test("warns that someone without access will not be notified", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByRole("button", { name: "Add", exact: true }).click();

    await page
      .getByPlaceholder("Write your feedback")
      .fill("@outside.contractor(example.com) please look");
    await expect(page.getByText(/not among the people this item is shared with/)).toBeVisible();
  });

  test("renders a stored mention as a name chip in the timeline", async ({ page }) => {
    await openAssetFeedback(page);
    await page.getByText("We don't use that term").click();
    // The timeline's chip: the collapsed sidebar names the signed-in account
    // with the same title (#2215).
    await expect(page.getByTestId("comment-body").getByTitle("sarah.chen@example.com")).toHaveText("@Sarah Chen");
  });

  test("a thread that named me waits on me as a mention", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/feedback");
    const list = page.getByRole("list", { name: "Waiting on you" });
    await expect(list.getByText(/mentioned you on "Q4 Revenue Dashboard"/)).toBeVisible();
  });
});
