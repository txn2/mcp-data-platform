import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Knowledge (#3333 to #3348), as people use it: they look something up, check
// where it comes from and correct it, and reviewers decide about insights.

const PHONE = { width: 390, height: 844 };
const main = (page: Page) => page.getByRole("main");
const title = (page: Page, name: string | RegExp) => page.getByRole("heading", { name, level: 1 });
const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name }).first();
const RECEIPTS = `/portal/knowledge/catalog?ref=${encodeURIComponent("mcp:dataset:(trino,acme-warehouse,iceberg.retail.receipts_daily)")}`;

async function open(page: Page, path: string) {
  await authenticate(page);
  // An old address goes on to the new one before it has loaded.
  await page.goto(path, { waitUntil: "commit" });
}

test("a page is found, read and corrected, and the correction is taken back", async ({ page }) => {
  await open(page, "/portal/knowledge/pages");
  await main(page).getByRole("searchbox").fill("returns without");
  await main(page).getByRole("link", { name: "Returns without a receipt" }).first().click();
  await expect(title(page, "Returns without a receipt")).toBeVisible();
  await button(page, "Edit").click();
  await expect(title(page, "Edit “Returns without a receipt”")).toBeVisible();
  await page.getByRole("textbox", { name: "Title" }).fill("Returns with no receipt");
  await button(page, "Save").click();
  await expect(title(page, "Returns with no receipt")).toBeVisible();
  await button(page, "Undo").click();
  await expect(title(page, "Returns without a receipt")).toBeVisible();
});

test("insights are decided by keyboard, one after the other, with a way back", async ({ page }) => {
  await open(page, "/portal/knowledge/insights?of=review");
  await main(page).getByRole("link", { name: /^The column amount/ }).press("Enter");
  await expect(title(page, /^The column amount/)).toBeVisible();
  await expect(page.getByText(/^\d+ of \d+$/)).toBeVisible();
  await page.keyboard.press("j");
  await expect(title(page, /^The column amount/)).toHaveCount(0);
  await expect(page.getByText(/^\d+ of \d+$/)).toBeVisible();
  await page.keyboard.press("k");
  await expect(title(page, /^The column amount/)).toBeVisible();
  await page.keyboard.press("a");
  await expect(page.getByText(/^Approved: “The column amount/)).toBeVisible();
  await expect(title(page, /^The column amount/)).toHaveCount(0);
  await button(page, "Undo").click();
  await expect(page.getByText("Undone")).toBeVisible();
  await page.keyboard.press("d");
  const reason = page.getByRole("dialog", { name: "Reason for declining" });
  await expect(reason.getByRole("textbox")).toBeFocused();
  await page.keyboard.type("add this as a note");
  await expect(reason.getByRole("textbox")).toHaveValue("add this as a note");
  await page.keyboard.press("Escape");
});

test("the old address of the review queue still opens it, on a phone too", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "/portal/knowledge#review");
  await expect(page).toHaveURL(/\/knowledge\/insights\?of=review$/);
  await expect(main(page).getByRole("link", { name: /^The column amount/ })).toBeVisible();
});

test("a change is undone with a reason", async ({ page }) => {
  await open(page, "/portal/knowledge/changes");
  await main(page).getByRole("link", { name: /Returns without a receipt/ }).first().click();
  await button(page, "Undo this change…").click();
  const ask = page.getByRole("dialog", { name: "Undo this change?" });
  await ask.getByRole("textbox").fill("It is only true in stores.");
  await ask.getByRole("button", { name: "Undo change" }).click();
  await expect(main(page).getByText(/Undone|was undone/).first()).toBeVisible();
});

test("the graph opens on everything, shows the links of one item, and its address opens the same", async ({ page }) => {
  await open(page, "/portal/knowledge/graph");
  const details = page.getByRole("complementary", { name: "Details" });
  await expect(details.getByRole("heading", { name: /items, .* links$/ })).toBeVisible();
  await page.getByRole("combobox", { name: "Search items" }).fill("Daily sales: start");
  await page.getByRole("option", { name: /^Daily sales: start here/ }).click();
  await expect(details.getByRole("heading", { name: "Daily sales: start here" })).toBeVisible();
  await button(page, "Show only links of this item").click();
  await button(page, "2 steps").click();
  await expect(page).toHaveURL(/around=.*steps=2/);
  await page.reload();
  await expect(details.getByRole("heading", { name: "Daily sales: start here" })).toBeVisible();
  await expect(button(page, "2 steps")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Table").click();
  await expect(page.getByRole("table", { name: "Items of the graph" })).toBeVisible();
});

test("the graph is moved with the mouse, and a press on an item selects it", async ({ page }) => {
  await open(page, `/portal/knowledge/graph?around=${encodeURIComponent("mcp:knowledge_page:kp-seed-2")}`);
  const drawing = page.getByRole("application");
  await expect(drawing).toBeVisible();
  const box = (await drawing.boundingBox())!;
  const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
  // The item in the center, before and after the drawing was moved.
  await page.mouse.move(x, y + 8);
  await page.mouse.down();
  await page.mouse.move(x + 80, y + 48, { steps: 4 });
  await page.mouse.up();
  await expect(page).not.toHaveURL(/item=/);
  await page.mouse.click(x + 80, y + 48);
  await expect(page).toHaveURL(/item=mcp%3Aknowledge_page%3Akp-seed-2/);
});

test("a table is described column by column, and the description is taken back", async ({ page }) => {
  await open(page, RECEIPTS);
  await expect(title(page, "receipts_daily")).toBeVisible();
  await button(page, "Add description for tax").click();
  await page.getByRole("textbox", { name: "Description of tax" }).fill("The sales tax, in US dollars.");
  await button(page, "Save").click();
  await expect(main(page).getByText("The sales tax, in US dollars.")).toBeVisible();
  await button(page, "Undo").click();
  await expect(main(page).getByText("The sales tax, in US dollars.")).toHaveCount(0);
});

test("the old tabs of the catalog open their lists, and Back returns to the list as it was", async ({ page }) => {
  await open(page, "/portal/knowledge/catalog#tags");
  await expect(page).toHaveURL(/\/knowledge\/catalog\/tags$/);
  await main(page).getByRole("searchbox").fill("daily");
  await expect(page).toHaveURL(/q=daily/);
  await main(page).getByRole("link", { name: "daily", exact: true }).first().click();
  await expect(title(page, "daily")).toBeVisible();
  await page.goBack();
  await expect(main(page).getByRole("searchbox")).toHaveValue("daily");
});

test("a memory is forgotten, and comes back", async ({ page }) => {
  await open(page, "/portal/knowledge/memory");
  const one = main(page).getByRole("link", { name: /^I take the sales before the new tills/ });
  await one.click();
  await button(page, "Forget").click();
  await expect(page.getByText(/^Forgotten|forgotten/).first()).toBeVisible();
  await button(page, "Undo").click();
  await expect(page.getByText("Undone")).toBeVisible();
});
