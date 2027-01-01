import { expect, test, type Page } from "@playwright/test";
import { given, signIn } from "../signIn";

// What an open page shows without being touched (#3601), as a Member of a
// project. LIVE_ITEM is the address of a work item, LIVE_PAGE its id,
// LIVE_WRITER_KEY the key of somebody else on the team, and LIVE_MENTION how
// the reader is named in a text.

const LIVE = "**/api/v1/portal/live*";
const LOST = "Live updates are interrupted.";
const discussion = (page: Page) => page.getByRole("region", { name: "Discussion", exact: true });
const arrived = (page: Page, count: number) => page.getByRole("button", { name: count === 1 ? "1 new comment" : `${count} new comments`, exact: true });

/** The item with its stream open, unless there is none to wait for. */
async function openItem(page: Page, streams = true): Promise<void> {
  await signIn(page);
  const stream = streams ? page.waitForResponse((r) => r.url().includes("/api/v1/portal/live?watch=") && r.ok()) : undefined;
  await page.goto(given("LIVE_ITEM"));
  await expect(discussion(page).getByRole("textbox", { name: "Write a comment" })).toBeVisible();
  await stream;
}

/** Writes a comment as somebody else, not through this page. */
async function write(body: string): Promise<void> {
  const res = await fetch(new URL("/api/v1/portal/threads", given("LIVE_BASE_URL")), {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-API-Key": given("LIVE_WRITER_KEY") },
    body: JSON.stringify({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: given("LIVE_PAGE"), format: "markdown", body }),
  });
  expect(res.status, await res.text()).toBeLessThan(300);
}

const mark = (what: string) => `${what} ${Date.now().toString(36)}`;

test("a comment shows by itself", async ({ page }) => {
  const read: string[] = [];
  page.on("request", (r) => { if (r.url().includes("/waiting?")) read.push(r.url()); });
  await openItem(page);
  const text = mark("Count the tills");
  const before = read.length;
  await write(`${text}, ${given("LIVE_MENTION")}`);
  // Well before the page would look by itself, which it does every 20 seconds.
  await expect(arrived(page, 1)).toBeVisible({ timeout: 8_000 });
  // The mention is in the Inbox, so its count is read again too.
  await expect.poll(() => read.length, { timeout: 8_000 }).toBeGreaterThan(before);
  await arrived(page, 1).click();
  await expect(discussion(page).getByText(text)).toBeVisible();
});

test("a page that was cut off shows what came", async ({ page, context }) => {
  await openItem(page);
  await context.setOffline(true);
  const texts = ["First", "Second", "Third"].map((t) => mark(t));
  await write(texts[0]!);
  // Longer than the server waits before it gives up on a page.
  await page.waitForTimeout(60_000);
  for (const text of texts.slice(1)) await write(text);
  await expect(arrived(page, 3)).toHaveCount(0);
  await context.setOffline(false);
  await expect(arrived(page, 3)).toBeVisible();
  await arrived(page, 3).click();
  // Each once, the newest first.
  const shown = async () => {
    const all = await discussion(page).innerText();
    return texts.map((t) => [all.split(t).length - 1, all.indexOf(t)] as const);
  };
  await expect.poll(async () => (await shown()).map(([times]) => times)).toEqual([1, 1, 1]);
  const at = (await shown()).map(([, place]) => place);
  expect(at).toEqual([...at].sort((a, b) => b - a));
  await expect(page.getByText(LOST)).toHaveCount(0);
});

test("with the stream blocked a comment still shows", async ({ page }) => {
  await page.route(LIVE, (route) => route.abort());
  await openItem(page, false);
  await expect(page.getByText(LOST)).toBeVisible({ timeout: 30_000 });
  const text = mark("Order the float");
  await write(text);
  // The page looks every 20 seconds.
  await expect(arrived(page, 1)).toBeVisible({ timeout: 45_000 });
  await arrived(page, 1).click();
  await expect(discussion(page).getByText(text)).toBeVisible();
  await page.unroute(LIVE);
  await expect(page.getByText(LOST)).toHaveCount(0, { timeout: 90_000 });
});
