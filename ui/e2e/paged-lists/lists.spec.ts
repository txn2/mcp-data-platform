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
  await page.getByRole("button", { name: "Sign in with the key" }).click();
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
  await open(page, "/portal/approvals");
  await page.getByLabel("Status").selectOption("denied");
  await expect(page.getByTestId("approvals-total")).toHaveText("135 requests");
  await expect(page.getByText("1–25 of 135", { exact: true })).toBeVisible();
  for (let n = 2; n <= 6; n++) {
    await page.getByRole("button", { name: "Next page" }).click();
    await expect(page.getByText(`${(n - 1) * 25 + 1}–${Math.min(n * 25, 135)} of 135`, { exact: true })).toBeVisible();
  }
  await expect(page.getByTestId(`approval-${env("LISTS_OLDEST")}`)).toBeVisible();

  await page.getByLabel("Type").selectOption({ label: "Applications" });
  await expect(page.getByTestId("approvals-total")).toHaveText("130 requests");
  await expect(page.getByText("1–25 of 130", { exact: true })).toBeVisible();
  await page.getByLabel("Type").selectOption({ label: "Calls" });
  await expect(page.getByTestId("approvals-total")).toHaveText("5 requests");
  await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);
});

test("events are filtered by date and exported whole", async ({ page }) => {
  await open(page, "/portal/admin#events");
  const n = env("LISTS_MATCHING");
  await page.getByLabel("Search events").fill(env("LISTS_SEARCH"));
  await expect(page.getByText(`Export saves all ${n} matching events.`)).toBeVisible();

  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("button", { name: "Export CSV" }).click(),
  ]);
  expect(download.suggestedFilename()).toBe("audit-events.csv");
  const lines = readFileSync((await download.path())!, "utf8").trimEnd().split("\n");
  expect(lines).toHaveLength(Number(n) + 1);
  await expect(page.getByRole("status")).toContainText(`It holds all ${n} matching events.`);

  // Up to yesterday there are none of them; from today, all.
  await page.getByLabel("To", { exact: true }).fill(await day(page, 1));
  await expect(page.getByText(/^Export saves/)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Export CSV" })).toBeDisabled();
  await page.getByLabel("To", { exact: true }).fill("");
  await page.getByLabel("From", { exact: true }).fill(await day(page, 1));
  await expect(page.getByText(`Export saves all ${n} matching events.`)).toBeVisible();
});
