import { expect, test, type Page } from "@playwright/test";
import { openTile, result, sent, tell, type TileOptions } from "../screenshots/mcpapp-host";

/**
 * The two tiles an assistant shows in a conversation: the platform (#3539) and
 * the rows of a query (#3540), each in a frame with a client that answers.
 */

const info = {
  name: "Store data",
  version: "1.200.0",
  description: "Sales, stock and suppliers of all stores.",
  agent_instructions: 'SESSION HANDLE: This call issued you session_id "dps_42".\n\nSearch before you write a query.',
  portal_url: "https://portal.example.com/",
  persona: { name: "store-analyst", display_name: "Store analyst", description: "You can read all store data." },
  failing_automations: [{ name: "nightly", reference: "mcp:script:s1", run_id: "r1" }],
  failing_automations_total: 1,
  notices: {
    feedback: [{ asset_id: "a1" }, { asset_id: "a2" }],
    feedback_total: 3,
    new_shares: [{ kind: "asset", id: "x1", name: "Price list.csv", shared_by: "lena@example.com" }],
  },
};
const facts = {
  connections: Array.from({ length: 10 }, (_, i) => `store-${i + 1}`),
  questions: ["How did the stores do last week?", "Which stores returned the most?"],
  people: { "lena@example.com": "Lena Fischer" },
  help: "help@example.com",
};
const brand = { brand_name: "Harbor Stores", brand_url: "https://harbor.example.com" };

const platform = (page: Page, more: Partial<TileOptions> = {}) =>
  openTile(page, { dir: "platform-info", config: brand, result: result(info, facts), width: 760, ...more });

test.describe("the platform", () => {
  test("says what it is connected to, as whom, and what waits", async ({ page }) => {
    const tile = await platform(page);
    await expect(tile.getByRole("heading", { name: "You are connected to Harbor Stores" })).toBeVisible();
    await expect(tile.getByText("Your persona is Store analyst. You can read all store data.")).toBeVisible();
    await expect(tile.getByRole("link", { name: "1 of your automations fails" })).toHaveAttribute("href", "https://portal.example.com/portal/automations/s1/runs/r1");
    await expect(tile.getByRole("link", { name: "3 new comments on your assets" })).toHaveAttribute("href", "https://portal.example.com/portal/feedback");
    await expect(tile.getByRole("link", { name: "Lena Fischer shared “Price list.csv” with you" })).toHaveAttribute("href", "https://portal.example.com/portal/assets/x1");
    await expect(tile.locator("p", { hasText: "10 connections:" })).toContainText("store-8 and 2 more");
    await tile.getByRole("button", { name: "and 2 more" }).click();
    await expect(tile.locator("p", { hasText: "10 connections:" })).toContainText("store-10");
    expect(await sent(page, "tools/call"), "comments and shares are reported once, so there is no second call").toHaveLength(0);
  });

  test("puts a question into the message, or copies it", async ({ page, context }) => {
    let tile = await platform(page);
    await tile.getByRole("button", { name: "How did the stores do last week?" }).click();
    await expect(tile.getByText("The question is in your message. Press Send there")).toBeVisible();
    expect((await sent(page, "ui/message"))[0].params).toEqual({
      role: "user", content: [{ type: "text", text: "How did the stores do last week?" }],
    });

    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    tile = await platform(page, { takesMessages: false });
    await tile.getByRole("button", { name: "Which stores returned the most?" }).click();
    await expect(tile.getByText("The question is copied. Paste it into your message")).toBeVisible();
  });

  test("offers the questions an administrator wrote before the others", async ({ page }) => {
    const tile = await platform(page, { config: { ...brand, questions: ["What sold best today?"] } });
    await expect(tile.getByRole("button", { name: "What sold best today?" })).toBeVisible();
    await expect(tile.getByRole("button", { name: "How did the stores do last week?" })).toHaveCount(0);
  });

  test("keeps the number of the session out of what it shows", async ({ page }) => {
    const tile = await platform(page);
    await tile.getByText("What the assistant was told").click();
    await expect(tile.getByText("Search before you write a query.")).toBeVisible();
    await expect(tile.locator(".tile")).not.toContainText("dps_42");
  });

  test("shows what others wrote as text", async ({ page }) => {
    const nasty = '<img src=x onerror="window.hit=1"><script>window.hit=1</script>';
    const tile = await platform(page, {
      config: { brand_name: nasty, brand_url: "javascript:alert(1)" },
      result: result(
        {
          ...info, name: nasty, version: nasty, persona: { name: "p", display_name: nasty, description: nasty },
          description: `${nasty}\n\n[press](javascript:alert(1)) ![x](https://elsewhere.example.com/x.png)`, agent_instructions: nasty, portal_url: "javascript:alert(1)",
          notices: { new_shares: [{ kind: "asset", id: '"><b>', name: nasty, shared_by: nasty }] },
        },
        { connections: [nasty], questions: [nasty], people: {} },
      ),
    });
    await expect(tile.getByRole("heading", { level: 2 })).toContainText("<img src=x");
    await expect(tile.locator("img, .tile script, .tile a")).toHaveCount(0);
    expect(await page.frames()[1].evaluate(() => (window as never as { hit?: number }).hit)).toBeUndefined();
  });

  test("tells somebody without a persona what to do", async ({ page }) => {
    const tile = await platform(page, { result: result({ ...info, persona: undefined }, facts) });
    await expect(tile.getByRole("heading", { name: "You are connected to Harbor Stores, but you cannot do anything yet" })).toBeVisible();
    await expect(tile.getByText("Write to help@example.com and ask for one.")).toBeVisible();
    await expect(tile.getByText("Try asking")).toHaveCount(0);
  });

  test("says that only the overview is missing, and tries again", async ({ page }) => {
    const tile = await platform(page, { result: { content: [], isError: true }, next: result(info, facts) });
    await expect(tile.getByText("You are connected, and the assistant can go on. Only this overview is missing.")).toBeVisible();
    await tile.getByRole("button", { name: "Try again" }).click();
    await expect(tile.getByRole("heading", { name: "You are connected to Harbor Stores" })).toBeFocused();
  });

  test("is as high as what is in it, and takes the colors of the program", async ({ page }) => {
    const tile = await platform(page);
    await expect(tile.getByText("Version 1.200.0")).toBeVisible();
    const heights = () => page.frames()[1].evaluate(() => [document.documentElement.scrollHeight, window.innerHeight]);
    await expect.poll(async () => { const [a, b] = await heights(); return a - b; }).toBe(0);
    const before = (await heights())[0];
    await tile.getByText("What the assistant was told").click();
    await expect.poll(async () => (await heights())[1]).toBeGreaterThan(before);

    await tell(page, { method: "ui/notifications/host-context-changed", params: { theme: "dark", styles: { variables: { "--color-background-primary": "rgb(48, 48, 46)" } } } });
    await expect(tile.locator(".tile")).toHaveCSS("background-color", "rgb(48, 48, 46)");
    await expect(tile.locator("html")).toHaveAttribute("data-theme", "dark");
  });
});

const names = ["Harbor Street", "Old Mill", "Lakeside", "North Gate", "Market Hall", "Mill Road", "River Park", "South Pier", "West End"];
const stores = {
  columns: [
    { name: "store", type: "varchar" }, { name: "region", type: "varchar(10)" }, { name: "sales", type: "decimal(12,3)" },
    { name: "price", type: "double" }, { name: "open_since", type: "date" },
  ],
  rows: names.map((store, i) => ({
    store, region: ["North", "South", "East"][i % 3], sales: i === 4 ? null : `${(i === 1 ? -1 : 1) * (1000 + i * 100)}.125`, price: 2.5 + i, open_since: `2020-01-0${i + 1}`,
  })),
  stats: { row_count: 9, duration_ms: 1240, truncated: false },
};
const query = { sql: "SELECT store, region, sum(total) AS sales\nFROM receipts", connection: "warehouse", ran: "December 22 at 4:10 PM, Chicago time", sums: ["sales"] };
const rows = (page: Page, more: Partial<TileOptions> = {}) =>
  openTile(page, { dir: "query-results", result: result(stores, query), width: 760, ...more });

test.describe("the rows of a query", () => {
  test("sorts, finds and opens rows with the keyboard", async ({ page }) => {
    const tile = await rows(page);
    await expect(tile.getByRole("heading", { name: "9 rows" })).toBeVisible();
    await tile.getByRole("button", { name: "Sales", exact: true }).press("Enter");
    await expect(tile.getByRole("columnheader", { name: "Sales" })).toHaveAttribute("aria-sort", "descending");
    await expect(tile.getByRole("rowheader").first()).toHaveText("West End");
    await expect(tile.getByRole("rowheader").last(), "a row without a value is last in both orders").toHaveText("Market Hall");

    await tile.getByRole("button", { name: "Old Mill" }).press("Enter");
    await expect(tile.getByRole("definition").nth(2)).toHaveText("-1,100.125");
    await expect(tile.getByRole("cell", { name: "Jan 2, 2020", exact: true })).toBeVisible();

    await tile.getByRole("searchbox", { name: "Find in the rows" }).fill("mill");
    await expect(tile.getByRole("heading", { name: "2 of 9 rows" })).toBeVisible();
    await tile.getByRole("searchbox", { name: "Find in the rows" }).fill("harbour");
    await expect(tile.getByText("No row has “harbour”.")).toBeVisible();
    await tile.getByRole("button", { name: "Show all rows" }).click();
    await expect(tile.getByRole("searchbox", { name: "Find in the rows" })).toBeFocused();
  });

  test("shows the query and where it ran", async ({ page }) => {
    const tile = await rows(page);
    await tile.getByText("The query", { exact: true }).click();
    await expect(tile.getByRole("region", { name: "The query" })).toHaveText(query.sql);
    await expect(tile.getByText("It ran on December 22 at 4:10 PM, Chicago time, on the connection warehouse, and took 1.2 seconds.")).toBeVisible();
  });

  test("adds up only what may be added up, and says so", async ({ page }) => {
    const tile = await rows(page);
    await tile.getByRole("button", { name: "Chart" }).click();
    await expect(tile.getByRole("list", { name: "Sales for each store" }).getByRole("listitem").first()).toHaveText(/West End\s*1,800.13/);
    await expect(tile.getByText("Largest first. 1 row has no value and is left out.")).toBeVisible();
    await expect(tile.getByLabel("Number").locator("option")).toHaveText(["Sales", "Price"]);

    await tile.getByLabel("For each", { exact: true }).selectOption({ label: "Region" });
    await expect(tile.getByText("Rows with the same region are added up.")).toBeVisible();
    // North holds Harbor Street, North Gate and River Park.
    await expect(tile.getByRole("listitem").filter({ hasText: "North" })).toContainText("3,900.38");
    await expect(tile.getByText("Price"), "a price is not offered where names repeat").toHaveCount(0);
  });

  test("draws days as a line that the arrow keys walk", async ({ page }) => {
    const tile = await rows(page);
    await tile.getByRole("button", { name: "Chart" }).click();
    await tile.getByLabel("For each", { exact: true }).selectOption({ label: "Open since" });
    const line = tile.getByRole("slider", { name: "Sales for each day" });
    await line.press("Home");
    await expect(line).toHaveAttribute("aria-valuetext", "Jan 1, 2020: 1,000.13");
    await line.press("ArrowRight");
    await expect(tile.getByText("Jan 2, 2020: -1,100.13")).toBeVisible();
  });

  test("copies the rows and asks the assistant to save them", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    // The clipboard is read on a page with an address of its own.
    await page.route("**/blank", (r) => r.fulfill({ contentType: "text/html", body: "<p>" }));
    await page.goto("/blank");
    const tile = await rows(page, {
      result: result({ ...stores, rows: [{ ...stores.rows[0], store: "=1+1" }, ...stores.rows.slice(1)] }, query),
    });
    await tile.getByRole("button", { name: "More" }).click();
    await tile.getByRole("menuitem", { name: "Copy the rows" }).click();
    await expect(tile.getByText("9 rows copied, with the names of the columns")).toBeVisible();
    const copied = (await page.evaluate(() => navigator.clipboard.readText())).split("\n");
    expect(copied[0]).toBe("store\tregion\tsales\tprice\topen_since");
    expect(copied[1], "a value that a spreadsheet would run is text").toBe("'=1+1\tNorth\t1000.125\t2.5\t2020-01-01");

    await tile.getByRole("button", { name: "More" }).click();
    await tile.getByRole("menuitem", { name: "Save as an asset" }).click();
    await expect.poll(async () => (await sent(page, "ui/message")).length).toBe(1);
    expect(JSON.stringify((await sent(page, "ui/message"))[0].params)).toContain("Save all rows of this query as an asset");
  });

  test("keeps every digit of a number that JavaScript would round", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.route("**/blank", (r) => r.fulfill({ contentType: "text/html", body: "<p>" }));
    await page.goto("/blank");
    const texts = ["9007199254740992", "-9007199254740993", "9007199254740993", "5", "-9007199254740992"];
    const exact = texts.map((t) => (t.length < 16 ? "" : t));
    const tile = await rows(page, {
      result: result(
        {
          columns: [{ name: "place", type: "varchar" }, { name: "order_id", type: "bigint" }, { name: "units", type: "bigint" }, { name: "owed", type: "decimal(38,2)" }],
          // The program that shows the tile has read the numbers already.
          rows: texts.map((t, i) => ({ place: i < 3 ? "North" : `Place ${i}`, order_id: Number(t), units: Number(t), owed: i === 0 ? "12345678901234567.895" : "1.50" })),
          stats: { row_count: 5 },
        },
        { ...query, sums: ["units"], exact: { order_id: exact, units: exact } },
      ),
    });
    const column = (n: number) => tile.locator(`tbody tr > :nth-child(${n})`);
    await expect(column(2)).toHaveText(texts);
    await expect(column(3).nth(2)).toHaveText("9,007,199,254,740,993");
    await expect(column(3).nth(2)).toHaveCSS("text-align", "right");
    await expect(column(4).first()).toHaveText("12,345,678,901,234,567.90");

    const down = ["9007199254740993", "9007199254740992", "5", "-9007199254740992", "-9007199254740993"];
    for (const name of ["Units", "Order id"]) {
      await tile.getByRole("button", { name, exact: true }).click();
      if ((await tile.getByRole("columnheader", { name }).getAttribute("aria-sort")) === "ascending") {
        await tile.getByRole("button", { name, exact: true }).click();
      }
      await expect(column(2), name).toHaveText(down);
    }

    await tile.getByRole("button", { name: "More" }).click();
    await tile.getByRole("menuitem", { name: "Copy the rows" }).click();
    await expect(tile.getByText("5 rows copied, with the names of the columns")).toBeVisible();
    const copied = (await page.evaluate(() => navigator.clipboard.readText())).split("\n");
    expect(copied.slice(1).map((r) => r.split("\t").slice(1, 3))).toEqual(down.map((t) => [t, t]));

    await tile.getByRole("button", { name: "Chart" }).click();
    await expect(tile.getByRole("listitem").filter({ hasText: "North" }), "the sum of the three").toContainText("9,007,199,254,740,992");
  });

  test("says on top that there are more rows", async ({ page }) => {
    const many = Array.from({ length: 120 }, (_, i) => ({ ...stores.rows[i % 9], store: `Store ${i}` }));
    let tile = await rows(page, { result: result({ ...stores, rows: many, stats: { row_count: 120, truncated: true, limit_applied: 120 } }, query) });
    await expect(tile.getByRole("heading", { name: "The first 120 rows" })).toBeVisible();
    await expect(tile.getByText("There are more rows. The query stops at 120. Ask a narrower question, or save the rows as an asset.")).toBeVisible();
    await expect(tile.getByText("50 of 120 are in view.")).toBeVisible();
    await tile.getByRole("button", { name: "Show 50 more rows" }).click();
    await expect(tile.getByRole("button", { name: "Store 50", exact: true })).toBeFocused();

    tile = await rows(page, { result: result({ ...stores, result_truncated: true, rows_shown: 9, row_count: 812, stats: { row_count: 812 } }, query) });
    await expect(tile.getByText("The query found 812, and the assistant takes only the first 9.")).toBeVisible();
  });

  test("offers full screen only where the program does, and leaves it with Escape", async ({ page }) => {
    let tile = await rows(page, { context: { availableDisplayModes: ["inline"] } });
    await expect(tile.getByRole("button", { name: "Table" })).toBeVisible();
    await expect(tile.getByRole("button", { name: "Full screen" })).toHaveCount(0);
    tile = await rows(page);
    await tile.getByRole("button", { name: "Full screen" }).click();
    await expect(tile.getByRole("button", { name: "Leave full screen" })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(tile.getByRole("button", { name: "Full screen", exact: true })).toBeFocused();
    expect((await sent(page, "ui/request-display-mode")).map((m) => m.params?.mode)).toEqual(["fullscreen", "inline"]);
  });

  test("tells found nothing, failed and not shown apart", async ({ page }) => {
    let tile = await rows(page, { result: result({ ...stores, rows: [] }, query) });
    await expect(tile.getByText("It worked, but no row fits.")).toBeVisible();

    const why = { ...query, sums: undefined, reason: "The table receipts_dayly does not exist.", query_id: "q_1" };
    tile = await rows(page, { result: { ...result({ error: { message: "x" } }, why), isError: true } });
    await expect(tile.getByRole("heading", { name: "The query failed" })).toBeVisible();
    await expect(tile.getByText("The table receipts_dayly does not exist. The assistant can correct it and try again.")).toBeVisible();
    await expect(tile.getByText("Query id for an administrator: q_1")).toBeVisible();

    tile = await rows(page, { result: { content: [{ type: "text", text: "store,sales" }] } });
    await expect(tile.getByRole("heading", { name: "The rows could not be shown" })).toBeVisible();
    await tile.getByRole("button", { name: "Run it again" }).click();
    await expect.poll(async () => JSON.stringify((await sent(page, "ui/message"))[0]?.params)).toContain("Run the query again");

    tile = await rows(page, { result: undefined, input: { sql: "SELECT 1" } });
    await expect(tile.getByText("Loading the rows")).toBeAttached();
    await tell(page, { method: "ui/notifications/tool-cancelled", params: { reason: "stopped" } });
    await expect(tile.getByText("It was stopped. The assistant can run it again.")).toBeVisible();
  });

  test("shows one single number large, and text as text", async ({ page }) => {
    let tile = await rows(page, { result: result({ columns: [{ name: "total_sales", type: "double" }], rows: [{ total_sales: 412300.456 }] }, query) });
    await expect(tile.getByText("Exactly 412,300.456")).toBeVisible();

    const nasty = '<img src=x onerror="window.hit=1">';
    tile = await rows(page, { result: result({ columns: [{ name: nasty, type: "varchar" }, { name: "b", type: "varchar" }], rows: [{ [nasty]: nasty, b: nasty }] }, { sql: nasty, connection: nasty, ran: nasty }) });
    await expect(tile.getByRole("rowheader")).toHaveText(nasty);
    await expect(tile.locator(".tile img")).toHaveCount(0);
  });

  test("fits a phone, with rows a finger can reach", async ({ browser }) => {
    const context = await browser.newContext({ viewport: { width: 390, height: 800 }, hasTouch: true, isMobile: true });
    const page = await context.newPage();
    const many = Array.from({ length: 30 }, (_, i) => ({ ...stores.rows[i % 9], store: `Store ${i}` }));
    const tile = await rows(page, { width: 370, result: result({ ...stores, rows: many }, query) });
    await expect(tile.getByText("10 of 30 are in view.")).toBeVisible();
    const table = tile.getByRole("region", { name: "Rows", exact: true });
    expect(await table.evaluate((e) => e.scrollHeight - e.clientHeight), "the conversation takes the upward strokes").toBeLessThanOrEqual(1);
    expect(await page.frames()[1].evaluate(() => document.documentElement.scrollWidth)).toBe(370);
    for (const b of await tile.getByRole("button").all()) {
      expect(Math.round((await b.boundingBox())!.height), await b.innerText()).toBeGreaterThanOrEqual(44);
    }
    await context.close();
  });
});
