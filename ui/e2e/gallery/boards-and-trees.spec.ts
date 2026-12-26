import { expect, test, type Page } from "@playwright/test";

/** Holds back the answers of the gallery's stand-in server, so what shows meanwhile can be read at any speed. */
const hold = (page: Page, on: boolean) => page.evaluate((h) => { document.documentElement.toggleAttribute("data-hold", h); }, on);

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/boards-and-trees");
  await page.getByRole("heading", { name: "Boards, trees and sections", exact: true }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const cards = (page: Page, board: string, column: string) =>
  specimen(page, board).getByRole("group", { name: new RegExp(`^${column}, `) }).getByRole("listitem");

test("a card moves with the keys, says where it is, and can be put back", async ({ page }) => {
  const board = specimen(page, "A board");
  const grip = board.getByRole("button", { name: /^Move Count the till at the back door once\./ });
  await grip.focus();
  await page.keyboard.press("Space");
  await expect(grip).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowDown");
  await expect(board.getByText("Backlog, 2 of 5", { exact: true })).toBeAttached();
  await expect(grip).toBeFocused();
  await expect(cards(page, "A board", "Backlog").nth(1)).toContainText("STORE-41");

  await page.keyboard.press("Escape");
  await expect(grip).toBeFocused();
  await expect(cards(page, "A board", "To Do").first()).toContainText("STORE-41");

  await page.keyboard.press("Space");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("Space");
  await expect(board.getByText("“Count the till at the back door once” moved to Backlog, 1 of 5")).toBeVisible();
  await expect(grip).toBeFocused();
  await board.getByRole("button", { name: "Undo" }).click();
  await expect(cards(page, "A board", "To Do").first()).toContainText("STORE-41");
});

test("the menu moves a card as well, and the cursor goes with it", async ({ page }) => {
  await cards(page, "A board", "To Do").first().getByRole("button", { name: /^Move or open/ }).click();
  await expect(page.getByRole("menuitem", { name: "Move up" })).toHaveAttribute("aria-disabled", "true");
  await page.getByRole("menuitem", { name: "Move to Closed" }).click();
  const moved = cards(page, "A board", "Closed").last();
  await expect(moved).toContainText("STORE-41");
  await expect(moved.getByRole("button", { name: "Count the till at the back door once", exact: true })).toBeFocused();
  await page.waitForTimeout(500);
  await expect(moved.getByRole("button", { name: "Count the till at the back door once", exact: true })).toBeFocused();
});

test("a card is dragged before another one", async ({ page }) => {
  const from = cards(page, "A board", "To Do").first();
  const to = cards(page, "A board", "Backlog").nth(1);
  await from.dragTo(to, { sourcePosition: { x: 60, y: 50 }, targetPosition: { x: 60, y: 4 } });
  await expect(cards(page, "A board", "Backlog").nth(1)).toContainText("STORE-41");
  await expect(cards(page, "A board", "To Do")).toHaveCount(3);
});

test("a refused move goes back, and the reason stays on the card until it is answered", async ({ page }) => {
  const board = specimen(page, "A move that is refused");
  await hold(page, true);
  await cards(page, "A move that is refused", "To Do").first().getByRole("button", { name: /^Move or open/ }).click();
  await page.getByRole("menuitem", { name: "Move to Backlog" }).click();
  await expect(cards(page, "A move that is refused", "Backlog").last()).toContainText("STORE-41");
  await hold(page, false);

  const back = cards(page, "A move that is refused", "To Do").first();
  await expect(back).toContainText("Moved back to To Do. Jordan Lee changed the due date a moment ago. Check it and try again.");
  await expect(back.getByRole("button", { name: "Count the till at the back door once", exact: true })).toBeFocused();
  await expect(board.getByRole("button", { name: "Undo" })).toHaveCount(0);
  await expect(board.getByText("The reason stands on it.")).toHaveCount(0);

  await back.getByRole("button", { name: "Try again" }).click();
  await expect(cards(page, "A move that is refused", "Backlog").last()).toContainText("STORE-41");
  await expect(board.getByRole("button", { name: "Undo" })).toBeVisible();
});

test("a question comes before the move, and without an answer nothing moves", async ({ page }) => {
  const move = async () => {
    await cards(page, "A board", "To Do").first().getByRole("button", { name: /^Move or open/ }).click();
    await page.getByRole("menuitem", { name: "Move to Blocked" }).click();
  };
  await move();
  const question = page.getByRole("dialog", { name: "Reason for blocking" });
  await question.getByRole("button", { name: "Cancel" }).click();
  await expect(question).toBeHidden();
  await expect(cards(page, "A board", "To Do").first()).toContainText("STORE-41");
  await expect(cards(page, "A board", "Blocked")).toHaveCount(2);

  await move();
  await question.getByLabel("Blocked by").fill("The new drawer");
  await question.getByRole("button", { name: "Move to Blocked" }).click();
  await expect(cards(page, "A board", "Blocked").last()).toContainText("The new drawer");
});

test("a locked column says why, before and after someone tries", async ({ page }) => {
  const board = "A column that nobody can move into";
  await expect(specimen(page, board).getByRole("group", { name: /^Signed off/ })).toContainText("Items move here only after approval.");
  const card = cards(page, board, "Open").first();
  await card.dragTo(cards(page, board, "Signed off").first(), { sourcePosition: { x: 60, y: 40 } });
  await expect(cards(page, board, "Open").first()).toContainText("Items move here only after approval.");
  await expect(cards(page, board, "Signed off")).toHaveCount(1);
});

test("200 cards show 20 in a column, and a card moved to the end is still seen", async ({ page }) => {
  await expect(cards(page, "200 cards", "To Do")).toHaveCount(20);
  await specimen(page, "200 cards").getByRole("group", { name: /^To Do/ }).getByRole("button", { name: /^Show \d+ more/ }).click();
  await expect(cards(page, "200 cards", "To Do").nth(20).getByRole("button").last()).toBeFocused();

  await cards(page, "200 cards", "Backlog").first().getByRole("button", { name: /^Move or open/ }).click();
  await page.getByRole("menuitem", { name: "Move to bottom" }).click();
  await expect(cards(page, "200 cards", "Backlog").last()).toContainText("STORE-42");
});

test("on a phone one column is on screen, and it follows the card", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  const board = specimen(page, "A board");
  await expect(board.getByRole("button", { name: /^To Do/ })).toHaveAttribute("aria-pressed", "true");
  await expect(board.getByRole("button", { name: /Press Space to pick up/ })).toHaveCount(0);
  await board.getByRole("button", { name: /^Move or open Count the till/ }).click();
  await page.getByRole("menuitem", { name: "Move to Backlog" }).click();
  await expect(board.getByRole("button", { name: /^Backlog/ })).toHaveAttribute("aria-pressed", "true");
  await expect(cards(page, "A board", "Backlog").last()).toContainText("STORE-41");
});

test("the tree is walked, folded and changed with the keys", async ({ page }) => {
  const tree = specimen(page, "Pages").getByRole("treegrid");
  const at = (name: string) => tree.getByRole("button", { name, exact: true });
  await expect(at("Returns")).toHaveAttribute("aria-current", "page");
  await at("Returns").focus();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await expect(at("Rules for each country")).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(at("Returns")).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(at("Rules for each country")).toHaveCount(0);
  await page.keyboard.press("End");
  await expect(at("Questions people ask")).toBeFocused();

  await page.keyboard.press("Alt+ArrowRight");
  await expect(specimen(page, "Pages").getByText("“Questions people ask” is now under Stores, 3 of 3")).toBeVisible();
  await expect(at("Questions people ask")).toBeFocused();
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(specimen(page, "Pages").getByText("“Questions people ask” is now at the top level, 4 of 4")).toBeVisible();
});

test("a page goes under another one from the menu, never under itself", async ({ page }) => {
  const pages = specimen(page, "Pages");
  await pages.getByRole("button", { name: "Move or add to How we count" }).click();
  await page.getByRole("menuitem", { name: "Move to…" }).click();
  const dialog = page.getByRole("dialog", { name: "Move “How we count”" });
  await expect(dialog).toContainText("9 pages below it will also be moved.");
  await expect(dialog.getByRole("radio", { name: /^Returns/ })).toHaveCount(0);
  await dialog.getByRole("searchbox").fill("stores");
  await dialog.getByRole("radio", { name: /^Stores/ }).check();
  await dialog.getByRole("button", { name: "Move here" }).click();
  await expect(pages.getByText("“How we count” is now under Stores, 3 of 3")).toBeVisible();
  await expect(pages.getByRole("button", { name: "How we count", exact: true })).toBeFocused();
});

test("a page is dragged onto another one, and refused with a reason", async ({ page }) => {
  const pages = specimen(page, "A page that is not moved");
  const row = (name: string) => pages.getByRole("row").filter({ has: page.getByRole("button", { name, exact: true }) });
  await row("Questions people ask").dragTo(row("About this project"));
  await expect(pages.getByText("Jordan Lee changed the order a moment ago.").last()).toBeVisible();
  await pages.getByRole("button", { name: "Try again" }).click();
  await expect(pages.getByText("“Questions people ask” is now under About this project, 1 of 1")).toBeVisible();
});

test("a page is found by its description, with what it stands under", async ({ page }) => {
  const pages = specimen(page, "Pages");
  await pages.getByRole("searchbox").fill("station");
  await expect(pages.getByRole("row")).toHaveCount(2);
  await expect(pages.getByRole("status").filter({ hasText: "1 page" })).toBeVisible();
  await pages.getByRole("searchbox").fill("zebra");
  await expect(pages.getByText("No matching pages.")).toBeVisible();
});

test("on a phone a tree shows one level, with the way back", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  const pages = specimen(page, "Pages");
  await expect(pages.getByRole("heading", { name: "How we count" })).toBeVisible();
  await pages.getByRole("button", { name: "1 page under Returns" }).click();
  await expect(pages.getByRole("heading", { name: "Returns" })).toBeFocused();
  await pages.getByRole("button", { name: "How we count" }).click();
  await expect(pages.getByRole("button", { name: "1 page under Returns" })).toBeFocused();
  await pages.getByRole("button", { name: "All pages" }).click();
  await expect(pages.getByRole("button", { name: "About this project", exact: true })).toBeVisible();
});

test("sections move, are named and are removed, and an item is taken out and put back", async ({ page }) => {
  const list = specimen(page, "Sections");
  const names = () => list.getByRole("heading", { level: 3 }).allInnerTexts().then((all) => all.map((x) => x.replace(/\s*\d+$/, "")).slice(-4));
  await list.getByRole("button", { name: /^Move the section Start here/ }).focus();
  await page.keyboard.press("Space");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Space");
  await expect(list.getByText("“Start here” is now section 2 of 4")).toBeVisible();
  expect(await names()).toEqual(["Numbers every week", "Start here", "When a store opens", "Old reports"]);

  await list.getByRole("button", { name: "Move or remove Store numbers" }).click();
  await page.getByRole("menuitem", { name: "Remove from the collection" }).click();
  await expect(list.getByText("“Store numbers” removed from the collection. The item itself is not deleted.")).toBeVisible();
  await expect(list.getByRole("button", { name: "receipts_daily", exact: true })).toBeFocused();
  await list.getByRole("button", { name: "Undo" }).click();
  await expect(list.getByRole("button", { name: "Store numbers", exact: true })).toBeVisible();

  await list.getByRole("button", { name: "More actions for section When a store opens" }).click();
  await page.getByRole("menuitem", { name: "Remove section…" }).click();
  const question = page.getByRole("dialog", { name: "Remove section “When a store opens”?" });
  await expect(question).toContainText("Its 3 items are also removed from the collection. The items themselves are not deleted.");
  await expect(question.getByRole("button", { name: "Cancel" })).toBeFocused();
  await question.getByRole("button", { name: "Remove section" }).click();
  await expect(question).toBeHidden();
  await expect(list.getByRole("button", { name: /^Old reports/ })).toBeFocused();
});

test("a refusal that nobody would see is also said where they are", async ({ page }) => {
  const board = specimen(page, "A move that is refused");
  await hold(page, true);
  await cards(page, "A move that is refused", "To Do").first().getByRole("button", { name: /^Move or open/ }).click();
  await page.getByRole("menuitem", { name: "Move to Backlog" }).click();
  await expect(cards(page, "A move that is refused", "Backlog").last().getByRole("button", { name: "Count the till at the back door once", exact: true })).toBeFocused();
  await expect(page.getByRole("menu")).toHaveCount(0);
  const elsewhere = specimen(page, "Sections to read").getByRole("button", { name: "Store numbers", exact: true });
  await elsewhere.focus();
  await hold(page, false);
  await expect(board.getByText("“Count the till at the back door once” was moved back, because the move could not be saved.")).toBeAttached();
  await expect(elsewhere).toBeFocused();
});
