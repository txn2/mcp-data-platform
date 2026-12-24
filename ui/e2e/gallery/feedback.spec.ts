import { expect, test, type Page } from "@playwright/test";

const open = async (page: Page, name: string) => {
  await page.goto("/portal/gallery/feedback");
  const panel = page.getByRole("group", { name, exact: true });
  await panel.scrollIntoViewIfNeeded();
  return panel;
};
const LIST = "Feedback on the weekly report";

test("a thread opens by keyboard, and the cursor comes back to it", async ({ page }) => {
  const panel = await open(page, LIST);
  const row = panel.getByRole("button", { name: /^Question Open/ });
  await row.focus();
  await page.keyboard.press("Enter");
  await expect(panel.getByRole("heading", { name: "Question" })).toBeFocused();
  await expect(panel.getByText("Which product line is this?")).toBeVisible();
  await panel.getByRole("button", { name: "Back to the list" }).press("Enter");
  await expect(row).toBeFocused();
});

test("open and closed are kept apart, and words find a thread", async ({ page }) => {
  const panel = await open(page, LIST);
  await expect(panel.getByRole("listitem")).toHaveCount(5);
  await panel.getByText("Closed 2").click();
  await expect(panel.getByRole("listitem")).toHaveCount(2);
  await panel.getByText("All", { exact: true }).click();
  await panel.getByRole("searchbox").fill("marcus");
  await expect(panel.getByRole("listitem")).toHaveCount(1);
  await panel.getByRole("searchbox").fill("zebra");
  await expect(panel.getByText("Nothing matches “zebra”.")).toBeVisible();
});

test("a passage that is spoken about opens what was said", async ({ page }) => {
  const panel = await open(page, LIST);
  await expect(panel.getByRole("listitem")).toHaveCount(5);
  await page.waitForTimeout(400);
  await page.getByText("Returns rose in eleven stores. Most came from one product line.").first().click({ position: { x: 30, y: 8 } });
  await expect(panel.getByRole("heading", { name: "Question" })).toBeFocused();
});

test("what was written is not lost without asking", async ({ page }) => {
  const panel = await open(page, LIST);
  await panel.getByRole("button", { name: "Add" }).click();
  const box = panel.getByRole("textbox", { name: "Message" });
  await expect(box).toBeFocused();
  await box.fill("The North total looks wrong.");
  for (const leave of ["Back to the list", "Cancel", "Close feedback"]) {
    await panel.getByRole("button", { name: leave }).click();
    const ask = page.getByRole("dialog", { name: "Discard your message?" });
    await expect(ask).toContainText("It has not been posted.");
    await ask.getByRole("button", { name: "Keep writing" }).click();
    await expect(box).toHaveValue("The North total looks wrong.");
  }
  await panel.getByRole("button", { name: "Back to the list" }).click();
  await page.getByRole("button", { name: "Throw away" }).click();
  await expect(panel.getByRole("button", { name: "Add" })).toBeFocused();
});

test("a post that is refused keeps the text, and is sent again", async ({ page }) => {
  const panel = await open(page, LIST);
  await panel.getByRole("button", { name: "Add" }).click();
  const box = panel.getByRole("textbox", { name: "Message" });
  await box.fill("Totals fail to add up.");
  await box.press("ControlOrMeta+Enter");
  await expect(panel.getByRole("alert")).toContainText("Your text is still here.");
  await expect(box).toHaveValue("Totals fail to add up.");
  await panel.getByRole("button", { name: "Try again" }).click();
  await expect(panel.getByRole("heading", { name: "Comment" })).toBeFocused();
  await expect(panel.getByTestId("thread-timeline")).toContainText("Totals fail to add up.");
});

test("feedback points at a passage pressed in the item, by keyboard too", async ({ page }) => {
  const panel = await open(page, LIST);
  await panel.getByRole("button", { name: "Add" }).click();
  await panel.getByRole("button", { name: "Point at a passage" }).click();
  await expect(panel.getByText("Press the passage your feedback is about.")).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect(panel.getByText("About this passage")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Choose another" })).toBeFocused();
  await panel.getByRole("button", { name: "Remove" }).click();
  await expect(panel.getByRole("button", { name: "Point at a passage" })).toBeVisible();
});

test("a rating needs stars, a decline needs what to change", async ({ page }) => {
  const panel = await open(page, "A new one");
  const kind = async (name: string) => {
    await panel.getByRole("combobox", { name: "Kind" }).click();
    await page.getByRole("option", { name }).click();
  };
  await kind("Rating");
  await expect(panel.getByRole("button", { name: "Post" })).toBeDisabled();
  await panel.getByRole("button", { name: "4 stars" }).click();
  await expect(panel.getByRole("button", { name: "Post" })).toBeEnabled();
  await kind("Decline");
  await expect(panel.getByRole("button", { name: "Decline" })).toBeDisabled();
  await panel.getByRole("textbox", { name: "Required changes" }).fill("Use the returns table.");
  await expect(panel.getByRole("button", { name: "Decline" })).toBeEnabled();
  await kind("Approval");
  await expect(panel.getByRole("button", { name: "Approve" })).toBeEnabled();
});

test("a status is set and taken back", async ({ page }) => {
  const panel = await open(page, "A correction");
  await panel.getByRole("button", { name: "Status: Seen" }).click();
  await page.getByRole("menuitem", { name: /Resolved/ }).click();
  await expect(panel.getByRole("button", { name: "Status: Resolved" })).toBeVisible();
  await expect(panel.getByTestId("thread-timeline")).toContainText("You resolved this");
  await expect(panel.getByText("This is closed. A reply opens it again.")).toBeVisible();
  await panel.getByTestId("thread-timeline").getByRole("button", { name: "Undo" }).click();
  await expect(panel.getByRole("button", { name: "Status: Seen" })).toBeVisible();
});

test("a reply is formatted, sent and followed", async ({ page }) => {
  const panel = await open(page, "A long conversation");
  await expect(panel.getByRole("button", { name: "Show 19 earlier replies" })).toBeVisible();
  const box = panel.getByRole("textbox", { name: "Reply" });
  await box.fill("done");
  await box.selectText();
  await panel.getByRole("button", { name: "Bold" }).click();
  await expect(box).toHaveValue("**done**");
  await panel.getByRole("button", { name: "Preview" }).click();
  await expect(panel.getByTestId("comment-preview").locator("strong")).toHaveText("done");
  await panel.getByRole("button", { name: "Reply and resolve" }).click();
  await expect(panel.getByRole("button", { name: "Status: Resolved" })).toBeVisible();
  await expect(box).toHaveValue("");
  await expect(panel.getByTestId("thread-timeline").locator("strong").last()).toBeInViewport();
});

test("who raised it says whether it is fixed, and what is still wrong", async ({ page }) => {
  const panel = await open(page, "Is it fixed");
  await expect(panel.getByText("Marcus Webb says it is.")).toBeVisible();
  await panel.getByRole("button", { name: "No, still wrong" }).click();
  const ask = page.getByRole("dialog", { name: "What is still wrong?" });
  await ask.getByRole("textbox").fill("It still says three.");
  await ask.getByRole("button", { name: "Send" }).click();
  await expect(panel.getByText("You say this is still wrong.")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Status: Open" })).toBeVisible();
});

test("everything else about a thread is behind More", async ({ page }) => {
  const panel = await open(page, "A correction");
  const more = panel.getByRole("button", { name: "More for this thread" });
  await more.click();
  await page.getByRole("menuitem", { name: /Let visitors see it/ }).click();
  const ask = page.getByRole("dialog", { name: "Let visitors see this conversation?" });
  await expect(ask).toContainText("all 2 messages");
  await ask.getByRole("button", { name: "Let visitors see it" }).click();
  await expect(panel.getByText("Visitors with a link can see this conversation.")).toBeVisible();
  await more.click();
  await page.getByRole("menuitem", { name: /Send to Knowledge/ }).click();
  const learned = panel.getByRole("textbox", { name: "What was learned?" });
  await expect(learned).toBeFocused();
  await learned.fill("short");
  await expect(panel.getByRole("button", { name: "Send to Knowledge" })).toBeDisabled();
  await learned.fill("The North region sold 3.9% more, not 4.2%.");
  await panel.getByRole("button", { name: "Send to Knowledge" }).click();
  await expect(panel.getByText("Now part of Knowledge.")).toBeVisible();
});

test("on a phone every kind is named in full and nothing scrolls sideways", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  const panel = await open(page, LIST);
  await panel.getByRole("button", { name: "Add" }).click();
  await panel.getByRole("button", { name: "More choices" }).click();
  await expect(panel.getByRole("radio", { name: "People here with access to it" })).toBeFocused();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
});
