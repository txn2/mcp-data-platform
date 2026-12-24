import { expect, test, type Locator, type Page } from "@playwright/test";

const open = async (page: Page) => {
  await page.goto("/portal/gallery/diagrams");
  await page.getByRole("heading", { name: "Diagrams", exact: true }).waitFor();
};
const diagram = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const box = (d: Locator, id: string) => d.locator(`[data-spot="box:${id}"]`);
const boxes = (d: Locator) => d.locator('[data-spot^="box:"]');
const canvas = (d: Locator) => d.locator('[data-slot="diagram-canvas"]');
const about = (d: Locator, name: string) => d.getByRole("complementary", { name: `About ${name}` });
const inView = (el: Locator, view: Locator) =>
  expect.poll(async () => {
    const [a, b] = [await el.boundingBox(), await view.boundingBox()];
    return a !== null && b !== null && a.x >= b.x && a.y >= b.y && a.x + a.width <= b.x + b.width && a.y + a.height <= b.y + b.height;
  }).toBe(true);

test.describe("with a mouse and a keyboard", () => {
  test.beforeEach(({ page }) => open(page));

  test("choosing one shows everything before and after it, and fades the rest", async ({ page }) => {
    const d = diagram(page, "Components");
    await box(d, "a1").click();
    await expect(box(d, "a1")).toHaveAttribute("aria-pressed", "true");
    // new-shift starts it. It writes shifts and reads two tables, and two of these are on the site.
    await expect(d.locator('[data-line="on"]')).toHaveCount(6);
    await expect(d.locator('[data-line="off"]')).toHaveCount(4);
    await expect(about(d, "plan_shifts")).toContainText("Through any number of steps: 1 before it, 4 after it.");
    await box(d, "a1").click();
    await expect(d.getByRole("complementary")).toHaveCount(0);
    await expect(d.locator('[data-line="on"]')).toHaveCount(0);
  });

  test("it is one stop of the Tab key, and the arrows follow the links", async ({ page }) => {
    const d = diagram(page, "Components");
    await expect(d.locator('[data-spot^="box:"][tabindex="0"]')).toHaveCount(1);
    await box(d, "h1").focus();
    await page.keyboard.press("ArrowRight");
    await expect(box(d, "a1")).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(about(d, "plan_shifts")).toBeVisible();
    await expect(box(d, "a1")).toBeFocused();
    await page.keyboard.press("End");
    await expect(box(d, "c1").or(box(d, "s1")).and(page.locator(":focus"))).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(d.getByRole("complementary")).toHaveCount(0);
    await expect(box(d, "a1")).toBeFocused();
    await expect(d.locator('[data-spot^="box:"][tabindex="0"]')).toHaveCount(1);
  });

  test("a link in the panel leads on, and closing goes back to the box", async ({ page }) => {
    const d = diagram(page, "Components");
    await box(d, "a1").click();
    await about(d, "plan_shifts").getByRole("button", { name: "shifts" }).click();
    await expect(about(d, "shifts").getByRole("heading", { name: "shifts" })).toBeFocused();
    await about(d, "shifts").getByRole("button", { name: "Close" }).click();
    await expect(box(d, "t1")).toBeFocused();
  });

  test("a thing opens, and one without a page has no button for it", async ({ page }) => {
    const d = diagram(page, "Components");
    await box(d, "a1").click();
    await d.getByRole("button", { name: "Open automation" }).click();
    await expect(page.locator("[data-opened]")).toHaveText("This would open plan_shifts.");
    await box(d, "c1").click();
    await expect(about(d, "store-managers")).toBeVisible();
    await expect(d.getByRole("button", { name: "Open channel" })).toHaveCount(0);
  });

  test("300 begin as groups at a size that can be read", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    await expect(boxes(d)).toHaveCount(25);
    await expect(d.getByRole("group", { name: "Size" })).toContainText("100%");
    const group = d.getByRole("button", { name: /People: tables.*1 failed/ });
    await group.click();
    await expect(boxes(d)).toHaveCount(36);
    await expect(page.locator(":focus")).toHaveAttribute("data-spot", /^box:n\d+$/);
    await d.getByRole("button", { name: "Close People: tables" }).click();
    await expect(group).toBeFocused();
    await expect(boxes(d)).toHaveCount(25);
  });

  test("with everything open, many lines wait until something is chosen", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    await d.getByRole("button", { name: "Open all groups" }).click();
    await expect(boxes(d)).toHaveCount(300);
    await expect(d.locator("[data-line]")).toHaveCount(0);
    await expect(d).toContainText("There are many links, so they show when you choose something.");
    await boxes(d).first().click();
    await expect(d.locator('[data-line="on"]').first()).toBeAttached();
    await d.getByRole("button", { name: "Close all groups" }).click();
    await expect(boxes(d)).toHaveCount(25);
  });

  test("finding a name opens its group and brings it into view", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    const find = d.getByRole("searchbox");
    await find.fill("deliveries.table_24");
    await expect(d.getByRole("status").filter({ hasText: "1 of" })).toHaveText("1 of 2");
    const current = d.locator('[aria-current="true"]');
    await expect(current).toContainText("deliveries.table_24");
    await expect(current).toHaveCSS("outline-style", "solid");
    await inView(current, canvas(d));
    const first = await current.getAttribute("data-spot");
    await find.press("Enter");
    await expect(current).not.toHaveAttribute("data-spot", first!);
    await inView(current, canvas(d));
    await find.press("Shift+Enter");
    await expect(current).toHaveAttribute("data-spot", first!);
    await expect(find).toBeFocused();
    await find.fill("zebra");
    await expect(d).toContainText("Nothing matches");
    await find.press("Escape");
    await expect(find).toHaveValue("");
  });

  test("the size has limits, all of it fits, and the wheel alone scrolls the page", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    const size = d.getByRole("group", { name: "Size" });
    const larger = size.getByRole("button", { name: "Larger" });
    for (let i = 0; i < 7; i++) await larger.click();
    await expect(size).toContainText("200%");
    await expect(larger).toBeDisabled();
    await expect(size.getByRole("button", { name: "Smaller" })).toBeFocused();

    await size.getByRole("button", { name: "Show all" }).click();
    const all = canvas(d);
    expect(await all.evaluate((el) => [el.scrollWidth <= el.clientWidth + 1, el.scrollHeight <= el.clientHeight + 1])).toEqual([true, true]);
    await size.getByRole("button", { name: "Normal size" }).click();
    await expect(size).toContainText("100%");
    await expect(size.getByRole("button", { name: "Show all" })).toBeFocused();

    await all.hover();
    await page.mouse.wheel(0, 60);
    await expect(size).toContainText("100%");
    await page.keyboard.down("Control");
    await page.mouse.wheel(0, 60);
    await page.keyboard.up("Control");
    await expect(size).toContainText("90%");
  });

  test("dragging the empty part moves it", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    await d.scrollIntoViewIfNeeded();
    const at = (await box(d, "me").boundingBox())!;
    await page.mouse.move(at.x + 60, at.y + 150);
    await page.mouse.down();
    await page.mouse.move(at.x - 40, at.y + 150, { steps: 4 });
    await page.mouse.up();
    expect(await canvas(d).evaluate((el) => el.scrollLeft)).toBe(100);
    await expect(d.getByRole("complementary")).toHaveCount(0);
  });

  test("the table holds the same facts, and a name leads to its row", async ({ page }) => {
    const d = diagram(page, "Components");
    await d.getByRole("button", { name: "Table", exact: true }).click();
    const table = d.getByRole("table");
    await expect(table.getByRole("row")).toHaveCount(11);
    const row = table.getByRole("row", { name: /remind_people/ }).filter({ has: page.getByRole("rowheader", { name: /remind_people/ }) });
    await expect(row).toContainText("Failed: the channel was not found");
    await expect(row).toContainText("people reads");
    await row.getByRole("button", { name: "store-managers" }).click();
    await expect(d.locator('[data-spot="row:c1"]')).toBeFocused();

    await d.getByRole("searchbox").fill("zebra");
    await d.getByRole("button", { name: "Clear the search" }).click();
    await expect(d.getByRole("searchbox")).toBeFocused();
    await expect(table.getByRole("row")).toHaveCount(11);
  });

  test("a long table shows more on request, and goes on from there", async ({ page }) => {
    const d = diagram(page, "Sources and dependents");
    await d.getByRole("button", { name: "Table", exact: true }).click();
    await expect(d.getByRole("rowheader")).toHaveCount(30);
    await d.getByRole("button", { name: "Show 50 more. 270 are left" }).click();
    await expect(d.getByRole("rowheader")).toHaveCount(80);
    await expect(d.getByRole("rowheader").nth(30).locator("[data-spot]")).toBeFocused();
    const me = d.getByRole("row").filter({ has: page.locator('[data-spot="row:me"]') });
    await me.getByRole("button", { name: "and 72 more" }).first().click();
    await expect(me.getByRole("cell").first().getByRole("button").nth(3)).toBeFocused();
  });

  test("versions say what is new, changed and removed in words", async ({ page }) => {
    const d = diagram(page, "Versions");
    await expect(d).toContainText("Version 4 beside version 3. 2 new, 1 changed, 1 removed.");
    await expect(box(d, "t4")).toContainText("Removed");
    await box(d, "a1").click();
    await expect(about(d, "plan_shifts")).toContainText("Changed: reads one more table");
  });

  test("what is known but not drawn is named, and is no button that does nothing", async ({ page }) => {
    const d = diagram(page, "Near by");
    await expect(about(d, "remind_people")).toContainText("tells, not drawn here");
    await expect(about(d, "remind_people").getByRole("button", { name: "store-managers" })).toHaveCount(0);
  });

  test("Try again keeps the cursor on the diagram, whatever the answer", async ({ page }) => {
    const d = diagram(page, "Parts that failed to load");
    const again = d.getByRole("button", { name: "Try again" });
    await again.focus();
    await page.keyboard.press("Enter");
    await expect(d.getByRole("heading", { level: 3 })).toBeFocused();
    await again.click();
    await expect(boxes(d)).toHaveCount(10);
    await expect(d.getByRole("heading", { level: 3 }).first()).toBeFocused();
  });
});

test.describe("on a phone", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
  test.beforeEach(({ page }) => open(page));

  test("the table comes first, and the drawing leads to what is said about a box", async ({ page }) => {
    const d = diagram(page, "Components");
    await expect(d.getByRole("table")).toBeVisible();
    await expect(canvas(d)).toHaveCount(0);
    await d.getByRole("button", { name: "Drawing" }).tap();
    await box(d, "h1").tap();
    await expect(about(d, "new-shift").getByRole("heading", { name: "new-shift" })).toBeFocused();
    await expect(about(d, "new-shift").getByRole("heading", { name: "new-shift" })).toBeInViewport();
  });
});
