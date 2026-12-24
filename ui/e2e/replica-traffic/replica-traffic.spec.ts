import { expect, test, type Page, type Response } from "@playwright/test";

// #3046: run by test/acceptance/issue_3046_test.go, which sends a site its
// traffic, turns recording off and on, and names who each case signs in as.
//
// The running platform has a metrics backend and traffic of its own, so the
// states it cannot be put in here are given to the page as the platform
// answers them: no metrics backend (503 from the observability routes), a
// range with no requests, a replica that stands out, and a failed read.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3046_test.go`);
  return v;
}

const REPLICAS = "/api/v1/admin/sites/traffic/replicas";
const HEALTH = "/portal/admin#health";

interface Replica {
  instance: string;
  requests: number;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("REPLICA_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(key).toHaveCount(0);
}

const card = (page: Page) => page.locator("main").first();
const asksFor = (range: string) => (r: Response) => r.url().includes(`${REPLICAS}?range=${range}`) && r.ok();

/** listsWhat checks the table has one row for each replica the platform answered, with its count. */
async function listsWhat(page: Page, answer: Response): Promise<void> {
  const { replicas } = (await answer.json()) as { replicas: Replica[] };
  expect(replicas.length).toBeGreaterThan(0);
  const rows = page.getByTestId("replicas").locator("tbody tr");
  await expect(rows).toHaveCount(replicas.length);
  for (const r of replicas) {
    const row = rows.filter({ hasText: r.instance });
    const shown = new Intl.NumberFormat(undefined, { notation: r.requests >= 10000 ? "compact" : "standard" }).format(r.requests);
    await expect(row.locator("td").nth(1)).toHaveText(shown);
  }
}

const answerWith = (page: Page, status: number, body: unknown) =>
  page.route(`**${REPLICAS}*`, (route) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) }));

const noMetrics = (page: Page) =>
  page.route("**/api/v1/observability/**", (route) =>
    route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ status: 503, title: "Service Unavailable", detail: "no metrics backend is configured" }) }),
  );

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("an administrator reads each replica's figures on Health, over the range chosen", async ({ page }) => {
  const day = page.waitForResponse(asksFor("24h"));
  await page.goto(HEALTH);
  await expect(page.getByText("Site traffic by replica")).toBeVisible();
  await listsWhat(page, await day);
  await expect(page.getByText("Requests to sites, across every site. MCP and API gateway calls are not counted.")).toBeVisible();
  await expect(card(page)).not.toContainText("X-Platform-Instance");
  const hour = page.waitForResponse(asksFor("1h"));
  await page.getByRole("button", { name: "1h", exact: true }).last().click();
  await listsWhat(page, await hour);
});

test("the figures show with no metrics backend", async ({ page }) => {
  await noMetrics(page);
  const day = page.waitForResponse(asksFor("24h"));
  await page.goto(HEALTH);
  await expect(page.getByText("Node metrics unavailable")).toBeVisible();
  await listsWhat(page, await day);
});

test("a failed read of the replicas leaves the rest of Health", async ({ page }) => {
  await noMetrics(page);
  await answerWith(page, 500, { status: 500, title: "Internal Server Error", detail: "the traffic rows could not be read" });
  await page.goto(HEALTH);
  await expect(page.getByText("Node metrics unavailable")).toBeVisible();
  await expect(page.getByText("the traffic rows could not be read")).toBeVisible();
});

test("a replica that stands out is marked, and an empty range says so", async ({ page }) => {
  const totals = (requests: number, p95: number) => ({ requests, classes: { "2xx": requests, "3xx": 0, "4xx": 0, "5xx": 0 }, p50_ms: 20, p95_ms: p95, p99_ms: p95 });
  await answerWith(page, 200, {
    range: "24h",
    recording: true,
    replicas: [
      { instance: "replica-a:8080", ...totals(100, 900) },
      { instance: "replica-b:8080", ...totals(100, 200) },
      { instance: "replica-c:8080", ...totals(100, 190) },
    ],
  });
  await page.goto(HEALTH);
  await expect(page.getByRole("row").filter({ hasText: "Slowest" })).toHaveText(/replica-a:8080/);
  await page.unroute(`**${REPLICAS}*`);
  await answerWith(page, 200, { range: "24h", recording: true, replicas: [] });
  await page.reload();
  await expect(page.getByText("No replica has answered a site request in this range.")).toBeVisible();
});

test("with recording off the card says so and links to the setting", async ({ page }) => {
  await page.goto(HEALTH);
  await expect(page.getByText("Site traffic is not being recorded.", { exact: false })).toBeVisible();
  await page.getByRole("link", { name: "Settings > Sites" }).click();
  await expect(page).toHaveURL(/\/portal\/admin\/settings\/sites$/);
});

test("the Sites page shows no replica and asks for none", async ({ page }) => {
  const asked: string[] = [];
  page.on("request", (r) => asked.push(r.url()));
  await page.goto("/portal/sites");
  await expect(page.getByRole("searchbox").first()).toBeVisible();
  await page.waitForLoadState("networkidle", { timeout: 15_000 }).catch(() => {});
  expect(asked.some((u) => u.includes("/api/v1/portal/sites"))).toBe(true);
  expect(asked.filter((u) => u.includes("/traffic/replicas"))).toEqual([]);
  await expect(page.locator("main").first()).not.toContainText(/replica/i);
});

test("someone who is not an administrator cannot open the dashboard", async ({ page }) => {
  const asked: string[] = [];
  page.on("request", (r) => asked.push(r.url()));
  await page.goto(HEALTH);
  await expect(page.getByRole("heading", { name: "Only administrators can open this page" })).toBeVisible();
  await expect(page.getByText("Site traffic by replica")).toHaveCount(0);
  expect(asked.filter((u) => u.includes("/traffic/replicas"))).toEqual([]);
});
