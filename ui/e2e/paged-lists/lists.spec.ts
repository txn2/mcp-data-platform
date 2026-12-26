import { readFileSync } from "fs";
import { expect, test, type Page } from "@playwright/test";

// test/acceptance/issue_3556_test.go and issue_3557_test.go run one case each.
//
// LISTS_BASE_URL is the portal's origin and LISTS_API_KEY the key of the
// person who reads the list. The events case also takes LISTS_SEARCH, a text
// LISTS_MATCHING events carry, all recorded today.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance`);
  return v;
}

async function open(page: Page, path: string): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("LISTS_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
  await page.goto(path);
}

/** A day where the browser is, as a date input takes it. */
const day = (page: Page, back: number) =>
  page.evaluate((n) => {
    const d = new Date();
    d.setDate(d.getDate() - n);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  }, back);

test("approvals says how many there are and reaches the last one", async ({ page }) => {
  await open(page, "/portal/approvals?f.status=denied#asked");
  await expect(page.getByText("1–50 of 135", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Next page", exact: true }).click();
  await expect(page.getByText("51–100 of 135", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Next page", exact: true }).click();
  await expect(page.getByText("101–135 of 135", { exact: true })).toBeVisible();
  await expect(page.locator(`main table a[href$="/approvals/${env("LISTS_OLDEST")}"]`)).toBeVisible();

  await page.goto("/portal/approvals?f.status=denied&f.type=rename#asked");
  await expect(page.getByText("1–50 of 130", { exact: true })).toBeVisible();
  await page.goto("/portal/approvals?f.status=denied&f.type=call#asked");
  await expect(page.locator("main table tbody tr")).toHaveCount(5);
  await expect(page.getByRole("button", { name: "Next page", exact: true })).toHaveCount(0);
});

test("events are filtered by date and exported whole", async ({ page }) => {
  const n = env("LISTS_MATCHING");
  const list = "/portal/admin/audit/events";
  await open(page, list);
  // The list opens on the last 24 hours.
  await page.getByRole("button", { name: "Remove Time: Last 24 hours" }).click();
  await page.getByRole("searchbox", { name: "Search by person, tool, purpose or error" }).fill(env("LISTS_SEARCH"));
  await expect(page.getByText(new RegExp(`^${n} of (more than )?[\\d,]+ events$`))).toBeVisible();

  await page.getByRole("button", { name: "Export…" }).click();
  const sheet = page.getByRole("dialog", { name: `Export ${n} events` });
  const [download] = await Promise.all([page.waitForEvent("download"), sheet.getByRole("button", { name: "Export", exact: true }).click()]);
  expect(download.suggestedFilename()).toMatch(/^events-[\d-]+\.csv$/);
  const lines = readFileSync((await download.path())!, "utf8").trimEnd().split("\n");
  expect(lines).toHaveLength(Number(n) + 1);
  await expect(page.getByText(` was saved with ${n} events.`, { exact: false })).toBeVisible();

  // Up to yesterday there are none of them; from yesterday, all.
  const search = `q=${encodeURIComponent(env("LISTS_SEARCH"))}`;
  const yesterday = await day(page, 1);
  await page.goto(`${list}?${search}&f.at=..${yesterday}`);
  await expect(page.getByText("No matching events")).toBeVisible();
  await expect(page.getByRole("button", { name: "Export…" })).toHaveCount(0);
  await page.goto(`${list}?${search}&f.at=${yesterday}..`);
  await expect(page.getByText(new RegExp(`^${n} of (more than )?[\\d,]+ events$`))).toBeVisible();
});
