import { expect, test, type Page } from "@playwright/test";

// #3069: the events of the Dashboard are filtered by connection.
// test/acceptance/issue_3069_test.go writes the events and runs each case.
//
// AUDIT_BASE_URL is the portal's origin and AUDIT_API_KEY an administrator's
// key. AUDIT_CONNECTION is a connection AUDIT_COUNT events used and
// AUDIT_OTHER one whose name starts with it. AUDIT_TOOL, AUDIT_TOOLKIT,
// AUDIT_SESSION and AUDIT_USER are what those events carry.

const EVENTS = "/api/v1/admin/audit/events/list?";

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3069_test.go`);
  return v;
}

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const rows = (page: Page) => page.getByRole("main").getByRole("table").getByRole("row").filter({ has: page.getByRole("link") });

/** Ticks one value of a filter, behind the one button for all of them. Its name is followed by how many events have it. */
async function choose(page: Page, filter: string, value: string): Promise<void> {
  await page.getByRole("button", { name: /^(More filters|Filters)$/ }).click();
  const filters = page.getByRole("dialog", { name: "Filters" });
  await filters.getByRole("group", { name: filter, exact: true }).getByRole("checkbox", { name: new RegExp(`^${escaped(value)}(\\s|$)`) }).check();
  await filters.getByRole("button", { name: /^Show / }).click();
  await expect(filters).toHaveCount(0);
}

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("AUDIT_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
});

test("the page narrows to one connection", async ({ page }) => {
  const connection = env("AUDIT_CONNECTION");
  await page.goto(`/portal/admin/audit/events?q=${env("AUDIT_TOOL")}`);
  await choose(page, "Connection", connection);
  await expect(rows(page)).toHaveCount(Number(env("AUDIT_COUNT")));
  // What every row has in common is said once, above them.
  await expect(page.getByRole("button", { name: `Remove Connection: ${connection}` })).toBeVisible();
  await expect(rows(page).filter({ hasText: env("AUDIT_OTHER") })).toHaveCount(0);
});

test("every filter set together is accepted", async ({ page }) => {
  const refused: string[] = [];
  page.on("response", (r) => {
    if (r.url().includes("/api/v1/admin/audit/") && r.status() >= 400) refused.push(`${r.status()} ${r.url()}`);
  });
  const chosen: Record<string, string> = {
    st: "failed", by: env("AUDIT_USER"), tool: env("AUDIT_TOOL"), kind: env("AUDIT_TOOLKIT"), con: env("AUDIT_CONNECTION"), src: "mcp", sess: env("AUDIT_SESSION"),
  };
  const asked = new URLSearchParams({ q: env("AUDIT_TOOL"), sort: "-ms" });
  for (const [filter, value] of Object.entries(chosen)) asked.set(`f.${filter}`, value);
  const answered = page.waitForResponse((r) => r.url().includes(EVENTS) && r.url().includes("f.st=failed"));
  await page.goto(`/portal/admin/audit/events?${asked}`);
  const sent = new URL((await answered).url()).searchParams;
  for (const [filter, value] of Object.entries(chosen)) expect(sent.get(`f.${filter}`), `${filter} was sent`).toBe(value);
  await expect(rows(page)).toHaveCount(1);
  expect(refused).toEqual([]);
});
