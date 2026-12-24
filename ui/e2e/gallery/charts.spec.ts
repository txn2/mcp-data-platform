import { expect, test, type Locator, type Page } from "@playwright/test";

const open = async (page: Page) => {
  await page.goto("/portal/gallery/charts");
  await page.getByRole("heading", { name: "Charts and figures" }).waitFor();
};
const chart = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const slider = (c: Locator) => c.getByRole("slider");
const moment = (c: Locator, i: number) => c.locator(`[data-moment="${i}"]`);
const readout = (c: Locator) => c.locator('[data-slot="chart-readout"]');

test.describe("with a mouse and a keyboard", () => {
  test.beforeEach(({ page }) => open(page));

  test("the arrows read every moment and Escape goes back to all", async ({ page }) => {
    const c = chart(page, "Requests");
    await slider(c).focus();
    await expect(slider(c)).toHaveAttribute("aria-valuetext", "Nothing chosen");
    await page.keyboard.press("ArrowLeft");
    await expect(slider(c)).toHaveAttribute("aria-valuetext", /^Tuesday, December 22: Answered [\d,]+, Sent on \d+, Not found \d+, Went wrong \d+$/);
    await page.keyboard.press("ArrowLeft");
    await expect(readout(c)).toContainText("Monday, December 21");
    await page.keyboard.press("Home");
    await expect(readout(c)).toContainText("Wednesday, December 16");
    await page.keyboard.press("ArrowLeft");
    await expect(readout(c)).toContainText("Wednesday, December 16");
    await page.keyboard.press("Escape");
    await expect(readout(c)).toContainText("Last 7 days");
    await expect(slider(c)).toBeFocused();
  });

  test("Enter opens what is behind a bar", async ({ page }) => {
    await slider(chart(page, "Requests")).focus();
    await page.keyboard.press("End");
    await page.keyboard.press("Enter");
    await expect(page.locator("[data-opened]")).toHaveText("This would open the requests of Tuesday, December 22.");
  });

  test("pointing reads and covers nothing, pressing chooses, pressing again goes back", async ({ page }) => {
    const c = chart(page, "Requests");
    await moment(c, 2).hover();
    await expect(readout(c)).toContainText("Friday, December 18");
    await page.mouse.move(0, 0);
    await expect(readout(c)).toContainText("Last 7 days");
    await moment(c, 2).click();
    await page.mouse.move(0, 0);
    await expect(readout(c)).toContainText("Friday, December 18");
    await expect(c.getByRole("link", { name: /^Show the [\d,]+ requests$/ })).toBeVisible();
    await moment(c, 2).click();
    await expect(readout(c)).toContainText("Last 7 days");
  });

  test("the drawing does not move while pointing along it", async ({ page }) => {
    const c = chart(page, "Not measured for two days");
    const heights = new Set<number>();
    for (const i of [0, 3, 9, 10, 13]) {
      await moment(c, i).hover();
      heights.add(Math.round((await slider(c).boundingBox())!.y));
    }
    expect(heights.size).toBeLessThanOrEqual(2);
  });

  test("the buttons go one further, and the cursor is never lost at the end", async ({ page }) => {
    const c = chart(page, "Requests");
    await moment(c, 5).click();
    await c.getByRole("button", { name: "The next day" }).click();
    await expect(readout(c)).toContainText("Tuesday, December 22");
    await expect(slider(c)).toBeFocused();
    await c.getByRole("button", { name: "Show all" }).click();
    await expect(slider(c)).toBeFocused();
  });

  test("zero, nothing to measure and not measured are told apart", async ({ page }) => {
    const gap = chart(page, "Not measured for two days");
    await moment(gap, 9).click();
    await expect(readout(gap)).toContainText("Answered not measured");
    await expect(moment(gap, 9).locator("*")).toHaveCount(0);
    await expect(gap.getByText("Not measured. This portal was being updated.")).toBeVisible();

    const zero = chart(page, "Few, and a day of none");
    await moment(zero, 3).click();
    await expect(readout(zero)).toContainText("Calls 0");
    // A mark on the line, unlike the gap.
    await expect(moment(zero, 3).locator("*")).toHaveCount(1);
    await expect(zero.getByRole("link")).toHaveCount(0);

    const none = chart(page, "Nothing to time");
    await expect(none.getByText("Nobody asked for a page in this time.")).toBeVisible();
    await slider(none).focus();
    await page.keyboard.press("End");
    await expect(slider(none)).toHaveAttribute("aria-valuetext", /Half waited less than nothing to time/);
  });

  test("a line stops at a gap instead of falling to zero", async ({ page }) => {
    const paths = await chart(page, "How long it took").locator("svg path[stroke]").evaluateAll((all) => all.map((p) => p.getAttribute("d")!));
    const drawn = paths.filter((d) => d.startsWith("M"));
    expect(drawn.some((d) => (d.match(/M/g) ?? []).length === 2)).toBe(true);
    expect(drawn.join("")).not.toContain("NaN");
  });

  test("what went wrong is hatched, so it is told apart without color", async ({ page }) => {
    const wrong = chart(page, "Requests").locator('[data-part="Went wrong"]').first();
    expect(await wrong.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain("repeating-linear-gradient");
  });

  test("every chart is also a table, the newest first, and stays one", async ({ page }) => {
    const c = chart(page, "Requests");
    const toggle = c.getByRole("button", { name: /show Requests as a table/ });
    await toggle.focus();
    await page.keyboard.press("Enter");
    const table = page.getByRole("region", { name: "Requests, as a table" });
    await expect(table.getByRole("columnheader")).toHaveText(["When", "Answered", "Sent on", "Not found", "Went wrong"]);
    await expect(table.getByRole("rowheader").first()).toHaveText("Tuesday, December 22");
    await expect(c.getByRole("button", { name: /as a chart/ })).toBeFocused();
    await page.getByRole("button", { name: "30 days" }).first().click();
    await expect(table.getByRole("rowheader")).toHaveCount(30);
  });

  test("a week goes by hour and by day, and stops at its edges", async ({ page }) => {
    const c = chart(page, "When it is used");
    await slider(c).focus();
    await page.keyboard.press("ArrowRight");
    await expect(slider(c)).toHaveAttribute("aria-valuetext", "Monday, 12 AM to 1 AM: 0 calls");
    await page.keyboard.press("ArrowUp");
    await expect(readout(c)).toContainText("Monday, 12 AM to 1 AM");
    await page.keyboard.press("ArrowDown");
    await expect(readout(c)).toContainText("Tuesday, 12 AM to 1 AM");
    await page.keyboard.press("End");
    await page.keyboard.press("ArrowDown");
    await expect(readout(c)).toContainText("Sunday, 11 PM to 12 AM");
    await expect(c.locator("[data-moment]")).toHaveCount(168);
  });

  test("own dates are checked, can be left, and end where they began", async ({ page }) => {
    const page1 = page.locator('[data-specimen="A page"]');
    const own = page1.getByRole("button", { name: "Own dates" });
    await own.click();
    await expect(page1.getByRole("textbox", { name: "From" })).toBeFocused();
    await page1.getByRole("textbox", { name: "From" }).fill("2026-12-19");
    await page1.getByRole("textbox", { name: "To" }).fill("2026-12-13");
    await page.keyboard.press("Enter");
    await expect(page1.getByRole("textbox", { name: "To" })).toBeFocused();
    await expect(page1.getByRole("alert")).toHaveText("The last day is before the first. Swap them, or choose a later one.");
    await page1.getByRole("textbox", { name: "To" }).fill("2026-12-20");
    await page1.getByRole("button", { name: "Show these days" }).click();
    await expect(own).toBeFocused();
    await expect(page1.getByText("Dec 19 to Dec 20. Compared with the 2 days before")).toBeVisible();
    await own.click();
    await page.keyboard.press("Escape");
    await expect(own).toBeFocused();
    await expect(page1.getByRole("textbox", { name: "From" })).toHaveCount(0);
  });

  test("Try again keeps the cursor on the chart, whatever the answer", async ({ page }) => {
    const c = chart(page, "Requests that failed to load");
    const again = c.getByRole("button", { name: /Try again/ });
    await again.focus();
    await page.keyboard.press("Enter");
    await expect(c).toBeFocused();
    await expect(again).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(slider(c)).toBeFocused();
  });

  test("a breakdown shows the rest on request", async ({ page }) => {
    const c = chart(page, "Many");
    await expect(c.getByRole("listitem")).toHaveCount(6);
    await c.getByRole("button", { name: "Show all 46" }).click();
    await expect(c.getByRole("listitem")).toHaveCount(46);
    await expect(c.getByRole("button", { name: "Show fewer" })).toBeFocused();
  });
});

test.describe("with a finger", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
  test.beforeEach(({ page }) => open(page));

  test("a press chooses, and three hours share a cell that is big enough", async ({ page }) => {
    const c = chart(page, "Requests");
    await moment(c, 1).tap();
    await expect(readout(c)).toContainText("Thursday, December 17");
    await expect(c.getByRole("link", { name: /Show the/ })).toBeVisible();

    const week = chart(page, "When it is used");
    await expect(week.locator("[data-moment]")).toHaveCount(56);
    expect((await moment(week, 0).boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await moment(week, 11).tap();
    await expect(readout(week)).toContainText("Tuesday, 9 AM to 12 PM");
  });

  test("a finger that slides reads along, and chooses where it is lifted", async ({ page }) => {
    const c = chart(page, "Requests");
    await c.scrollIntoViewIfNeeded();
    const from = (await moment(c, 1).boundingBox())!;
    const to = (await moment(c, 4).boundingBox())!;
    const y = from.y + from.height / 2;
    const touch = await page.context().newCDPSession(page);
    const send = (type: "touchStart" | "touchMove" | "touchEnd", x?: number) =>
      touch.send("Input.dispatchTouchEvent", { type, touchPoints: x === undefined ? [] : [{ x, y }] });
    await send("touchStart", from.x + 5);
    for (let i = 1; i <= 6; i++) await send("touchMove", from.x + 5 + ((to.x - from.x) * i) / 6);
    await expect(readout(c)).toContainText("Sunday, December 20");
    await send("touchEnd");
    await expect(readout(c)).toContainText("Sunday, December 20");
    await expect(slider(c)).toHaveAttribute("aria-valuenow", "5");
  });
});
