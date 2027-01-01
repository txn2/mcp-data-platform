import { expect, test, type Page } from "@playwright/test";
import { followRequests } from "../idle";

// #3046: run by test/acceptance/issue_3046_test.go, which sends a site its
// traffic, turns recording off and on, and names who each case signs in as.
//
// The running platform has a metrics backend and traffic of its own, so the
// states it cannot be put in here are given to the page as the platform
// answers them: no metrics backend, a range with no requests, a replica that
// stands out, and a failed read.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3046_test.go`);
  return v;
}

const NUMBERS = "/api/v1/admin/dashboard/health";
const HEALTH = "/portal/admin/audit/health";
const TITLE = "Site traffic by instance";

interface Copy {
  name: string;
  requests: number;
}

interface Health {
  metrics: string;
  systems: unknown[];
  copies: unknown[];
  sites: { recording: boolean; copies: Copy[]; earlier?: Copy };
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("REPLICA_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

const card = (page: Page) => page.getByRole("region", { name: TITLE });

/**
 * Gives the page the platform's own answer, changed where a case asks for it, and returns the newest one given for a range.
 * The page asks again while it is open, and the platform goes on counting, so the first answer is not what it shows later.
 */
async function change(page: Page, with_: (health: Health) => Health = (health) => health): Promise<(range?: string) => Health | undefined> {
  const given = new Map<string | undefined, Health>();
  await page.route((url) => url.pathname === NUMBERS, async (route) => {
    const answer = await route.fetch();
    if (!answer.ok()) return route.fulfill({ response: answer });
    const health = with_((await answer.json()) as Health);
    given.set(new URL(route.request().url()).searchParams.get("at") ?? undefined, health).set(undefined, health);
    return route.fulfill({ response: answer, json: health });
  });
  return (range) => given.get(range);
}

/** listsWhat checks the table has one row for each copy that answered a request, with its count. */
async function listsWhat(page: Page, given: () => Health | undefined): Promise<void> {
  const rows = card(page).locator("tbody tr");
  await expect(async () => {
    const sites = given()?.sites;
    const copies = [...(sites?.copies ?? []), ...(sites?.earlier ? [sites.earlier] : [])].filter((c) => c.requests > 0);
    expect(copies.length).toBeGreaterThan(0);
    expect(await rows.count()).toBe(copies.length);
    for (const c of copies) {
      const row = c.name ? rows.filter({ has: page.locator(`[title="${c.name}"]`).or(page.getByText(c.name, { exact: true })) }) : rows.filter({ hasText: "Earlier instances" });
      await expect(row.locator("td").first()).toHaveText(new Intl.NumberFormat("en-US").format(c.requests), { timeout: 500 });
    }
  }).toPass({ timeout: 30_000 });
}

const noMetrics = (health: Health): Health => ({ ...health, metrics: "off", copies: [] });

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("an administrator reads each replica's figures on Health, over the range chosen", async ({ page }) => {
  const given = await change(page);
  await page.goto(HEALTH);
  await listsWhat(page, given);
  await expect(card(page).getByText(/^Requests to all sites, .+ Tool and API calls are not included\./)).toBeVisible();
  await expect(page.locator("main").first()).not.toContainText("X-Platform-Instance");
  await page.getByRole("button", { name: "1 hour", exact: true }).click();
  await listsWhat(page, () => given("1h"));
});

test("the figures show with no metrics backend", async ({ page }) => {
  const given = await change(page, noMetrics);
  await page.goto(HEALTH);
  await expect(page.getByText("Data for each instance is not available")).toBeVisible();
  await listsWhat(page, given);
});

test("a failed read of the numbers leaves the rest of the Dashboard", async ({ page }) => {
  await page.route((url) => url.pathname === NUMBERS, (route) => route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ status: 500, title: "Internal Server Error", detail: "the numbers could not be loaded" }) }));
  await page.goto(HEALTH);
  await expect(page.getByText("The platform status could not be loaded")).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("The platform itself is running.")).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Events/ })).toBeVisible();
});

test("a replica that stands out is marked, and an empty range says so", async ({ page }) => {
  const copy = (name: string, p95_ms: number, slow = false) => ({ name, requests: 100, server_errors: 0, half_ms: 20, p95_ms, p99_ms: p95_ms, slow });
  let copies: Copy[] = [copy("replica-a", 900, true), copy("replica-b", 200), copy("replica-c", 190)];
  await change(page, (health) => ({ ...health, sites: { recording: true, copies } }));
  await page.goto(HEALTH);
  await expect(card(page).getByRole("row").filter({ has: page.getByText("Slow", { exact: true }) })).toHaveText(/replica-a/);
  copies = [];
  await page.reload();
  await expect(card(page).getByText("No site requests in this period.")).toBeVisible();
});

test("with recording off the card says so and links to the setting", async ({ page }) => {
  await page.goto(HEALTH);
  await expect(card(page).getByText("Site traffic is not recorded.", { exact: false })).toBeVisible();
  await card(page).getByRole("button", { name: "Turn it on in Settings under Sites" }).click();
  await expect(page).toHaveURL(/\/portal\/admin\/settings\/sites$/);
});

test("the Sites page shows no replica and asks for none", async ({ page }) => {
  const asked: string[] = [];
  page.on("request", (r) => asked.push(r.url()));
  const requestsEnded = followRequests(page);
  await page.goto("/portal/sites");
  await expect(page.getByRole("searchbox").first()).toBeVisible();
  await requestsEnded(15_000).catch(() => {});
  expect(asked.some((u) => u.includes("/api/v1/portal/sites"))).toBe(true);
  expect(asked.filter((u) => u.includes("/traffic/replicas"))).toEqual([]);
  await expect(page.locator("main").first()).not.toContainText(/replica/i);
});

test("someone who is not an administrator cannot open the dashboard", async ({ page }) => {
  const asked: string[] = [];
  page.on("request", (r) => asked.push(r.url()));
  await page.goto(HEALTH);
  await expect(page.getByRole("heading", { name: "This page is for administrators" })).toBeVisible();
  await expect(page.getByText(TITLE)).toHaveCount(0);
  expect(asked.filter((u) => u.includes(NUMBERS))).toEqual([]);
});
