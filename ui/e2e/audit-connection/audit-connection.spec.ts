import { expect, test, type Page } from "@playwright/test";

// #3069: the portal's audit page filters by connection.
// test/acceptance/issue_3069_test.go writes the events and runs each case.
//
// AUDIT_BASE_URL is the portal's origin and AUDIT_API_KEY an administrator's
// key. AUDIT_CONNECTION is a connection AUDIT_COUNT events used and
// AUDIT_OTHER one whose name starts with it. AUDIT_TOOL, AUDIT_TOOLKIT,
// AUDIT_SESSION and AUDIT_USER are what those events carry.

const EVENTS = "/api/v1/admin/audit/events?";

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3069_test.go`);
  return v;
}

async function choose(page: Page, facet: string, option: string): Promise<void> {
  await page.getByRole("combobox", { name: facet, exact: true }).click();
  await page.getByRole("option", { name: option, exact: true }).click();
}

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/?login=api_key");
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("AUDIT_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
  await page.goto("/portal/admin/audit");
  await page.getByRole("tab", { name: "Events", exact: true }).click();
  await expect(page.getByRole("combobox", { name: "Filter by connection", exact: true })).toBeVisible();
});

test("the page narrows to one connection", async ({ page }) => {
  const connection = env("AUDIT_CONNECTION");
  const rows = page.locator("main table tbody tr");
  await choose(page, "Filter by connection", connection);
  await expect(rows).toHaveCount(Number(env("AUDIT_COUNT")));
  await expect(rows.getByRole("cell", { name: connection, exact: true })).toHaveCount(Number(env("AUDIT_COUNT")));
  await expect(rows.filter({ hasText: env("AUDIT_OTHER") })).toHaveCount(0);
});

test("every filter set together is accepted", async ({ page }) => {
  const refused: string[] = [];
  page.on("response", (r) => {
    if (r.url().includes("/api/v1/admin/audit/") && r.status() >= 400) refused.push(`${r.status()} ${r.url()}`);
  });
  await page.getByRole("textbox", { name: "Search events" }).fill(env("AUDIT_TOOL"));
  await choose(page, "Filter by user", env("AUDIT_USER"));
  await choose(page, "Filter by tool", env("AUDIT_TOOL"));
  await choose(page, "Filter by toolkit", env("AUDIT_TOOLKIT"));
  await choose(page, "Filter by connection", env("AUDIT_CONNECTION"));
  await choose(page, "Filter by source", "mcp");
  await page.getByRole("textbox", { name: "Filter by session ID" }).fill(env("AUDIT_SESSION"));
  const answered = page.waitForResponse((r) => r.url().includes(EVENTS) && r.url().includes("success=false"));
  await choose(page, "Filter by status", "Failed");
  const sent = new URL((await answered).url()).searchParams;
  for (const name of ["search", "user_id", "tool_name", "toolkit_kind", "connection", "source", "session_id"]) {
    expect(sent.get(name), `${name} was sent`).toBeTruthy();
  }
  await expect(page.locator("main table tbody tr")).toHaveCount(1);
  await page.getByText("Duration", { exact: true }).click();
  await expect(page.locator("main table tbody tr")).toHaveCount(1);
  expect(refused).toEqual([]);
});
