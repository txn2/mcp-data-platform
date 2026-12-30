import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Projects (#3315 to #3330), as people spend their day in one: moving work,
// writing it, answering in it and finding what is late, by keyboard and on a
// phone.

const WORK = "/portal/projects/prj_web/work";
const PICK = "Pick which locations take bookings";
const column = (page: Page, name: string) => page.getByRole("group", { name: new RegExp(`^${name}, `) });

async function open(page: Page, address: string) {
  await authenticate(page);
  await page.goto(address);
}

test("work is moved by keyboard, with a question where one is needed, and taken back", async ({ page }) => {
  await open(page, WORK);
  await page.getByRole("button", { name: `Move or open ${PICK}` }).press("Enter");
  await page.getByRole("menuitem", { name: "Move to Blocked", exact: true }).press("Enter");
  await expect(page.getByRole("dialog", { name: "Reason for blocking" })).toBeVisible();
  await page.getByRole("textbox", { name: "Reason" }).fill("The managers have to answer first");
  await page.getByRole("button", { name: "Move to Blocked" }).press("Enter");
  await expect(column(page, "Blocked").getByRole("button", { name: PICK, exact: true })).toBeFocused();
  await expect(column(page, "Blocked")).toContainText("The managers have to answer first");
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(column(page, "To Do").getByText(PICK)).toBeVisible();
});

test("a card is dragged to another column", async ({ page }) => {
  await open(page, WORK);
  const card = page.getByRole("listitem").filter({ hasText: PICK });
  await card.dragTo(column(page, "Backlog"));
  await expect(column(page, "Backlog").getByText(PICK)).toBeVisible();
});

test("a new work item takes a title and the Enter key", async ({ page }) => {
  await open(page, WORK);
  await page.getByRole("button", { name: "New work item" }).press("Enter");
  await expect(page.getByRole("textbox", { name: "Title" })).toBeFocused();
  await page.keyboard.type("Order the tills");
  await page.keyboard.press("Enter");
  await expect(column(page, "Backlog").getByText("Order the tills")).toBeVisible();
});

test("an item is answered in, and Back returns to the board as it was filtered", async ({ page }) => {
  await open(page, `${WORK}?q=locations`);
  await page.getByRole("button", { name: PICK, exact: true }).press("Enter");
  await expect(page.getByRole("heading", { name: PICK })).toBeVisible();
  await page.getByRole("textbox", { name: "Write a comment" }).fill("Shall we start with two?");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByText("Shall we start with two?").last()).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/work\?q=locations$/);
  await expect(page.getByRole("searchbox").or(page.getByRole("textbox", { name: "Search work items" })).first()).toHaveValue("locations");
});

test("what somebody else changed is not written over", async ({ page }) => {
  await open(page, `${WORK}/WEB-23`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("textbox", { name: "Title" }).fill("Pick the locations that take bookings");
  await page.evaluate(() => fetch("/api/v1/portal/projects/prj_web/work/WEB-23", { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ title: "Pick three locations" }) }));
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText(/changed this while you were editing/)).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Title" })).toHaveValue("Pick the locations that take bookings");
});

test("what is late is one press away, in a project and in all of them", async ({ page }) => {
  await open(page, WORK);
  await page.getByRole("button", { name: /^Overdue \d/ }).click();
  await expect(page.getByText("Send reminders in batches")).toBeVisible();
  await expect(page.getByText(PICK)).toBeHidden();
  // My work is a part of Work (#3709): its old addresses lead there, and Back to where the person was.
  await page.goto("/portal/my-work?late=1");
  await expect(page).toHaveURL(/\/work\?f\.due=late&f\.due=today#my-work$/);
  await expect(page.getByRole("tab", { name: /^My work/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("region", { name: "Overdue" }).getByRole("link", { name: "Ask for the figures of November" })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(new RegExp(`${WORK}`));
});

test("an old address of a page's editor still opens it", async ({ page }) => {
  await open(page, "/portal/projects/prj_web/knowledge/kp_web_tills/edit");
  await expect(page.getByRole("heading", { name: "Edit The tills" })).toBeVisible();
  await expect(page).toHaveURL(/kp_web_tills\?edit=1$/);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test("work is moved from its card", async ({ page }) => {
    await open(page, WORK);
    await page.getByRole("button", { name: `Move or open ${PICK}` }).tap();
    await page.getByRole("menuitem", { name: "Move to Backlog", exact: true }).tap();
    await page.getByRole("button", { name: /^Backlog/ }).first().tap();
    await expect(page.getByText(PICK).first()).toBeVisible();
  });

  for (const part of ["", "/work", "/work?view=list", "/work/WEB-23", "/work/WEB-2", "/timeline", "/knowledge", "/knowledge/kp_web_tills", "/resources", "/team", "/details"]) {
    test(`it fits: ${part || "the overview"}`, async ({ page }) => {
      await open(page, `/portal/projects/prj_web${part}`);
      await expect(page.getByRole("heading", { level: 1, name: "Northwind website" })).toBeVisible();
      await expect(page.getByRole("status", { name: /^Loading/ })).toHaveCount(0);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    });
  }
});
