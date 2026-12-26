import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The Dashboard (#3435 to #3440), as an administrator uses it: is something
// wrong, what, since when, and the way to the rows and to the repair.

const PHONE = { width: 390, height: 844 };

async function open(page: Page, path = "/admin") {
  await authenticate(page);
  await page.goto(`/portal${path}`);
  await expect(page.getByRole("heading", { name: "Dashboard", level: 1 })).toBeVisible();
}

const tab = (page: Page, name: RegExp | string) => page.getByRole("tab", { name });
const attention = (page: Page) => page.getByRole("region", { name: "Needs attention" });

test("what is wrong stands first, and leads to its requests", async ({ page }) => {
  await open(page);
  await expect(attention(page).getByRole("heading", { name: "5 items need attention" })).toBeVisible();
  await attention(page).getByRole("button", { name: "Show", exact: true }).click();
  await expect(attention(page).getByText("File storage does not respond", { exact: true })).toBeVisible();
  await attention(page).getByRole("button", { name: "View requests" }).click();
  await expect(page).toHaveURL(/\/admin\/audit\/api\/acme-billing-api\?at=1h$/);
  await expect(tab(page, /^API Gateway/)).toHaveAttribute("aria-selected", "true");
  await page.goBack();
  await expect(tab(page, "MCP")).toHaveAttribute("aria-selected", "true");
});

test("a number leads to exactly the calls it counted", async ({ page }) => {
  await open(page, "/admin?at=24h");
  const failed = page.getByRole("link", { name: /, show Failed$/ });
  const count = ((await failed.textContent()) ?? "").trim();
  await failed.click();
  await expect(page.getByRole("button", { name: "Remove Result: Failed" })).toBeVisible();
  await expect(page.getByText(new RegExp(`^${count} of [\\d,]+ events$`))).toBeVisible();
});

test("the tabs are gone through by keyboard, and an event opens and closes", async ({ page }) => {
  await open(page);
  await tab(page, "MCP").focus();
  for (const name of [/^API Gateway/, /^Health/, /^Indexing/, /^Events/]) {
    await page.keyboard.press("ArrowRight");
    await expect(tab(page, name)).toBeFocused();
  }
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/admin\/audit\/events$/);
  const first = page.getByRole("table").getByRole("link").first();
  await first.press("Enter");
  const sheet = page.getByRole("dialog");
  await expect(sheet.getByText("About this call")).toBeVisible();
  await page.keyboard.press("j");
  await expect(sheet.getByText(/^2 of /)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
});

test("messages that failed for one reason are sent again together", async ({ page }) => {
  await open(page, "/admin/audit/delivery");
  await page.getByRole("button", { name: "Send again…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Send 52" }).click();
  await expect(page.getByText("52 messages are being sent again")).toBeVisible();
  await expect(page.getByText("52 messages were sent again")).toBeVisible({ timeout: 20_000 });
});

test("a failed item is tried again, and one is taken off after a question", async ({ page }) => {
  await open(page, "/admin/audit/indexing");
  await page.getByRole("button", { name: "Try again: Q4 Revenue Dashboard" }).click();
  await expect(page.getByText("1 item is being indexed again")).toBeVisible();
  await page.getByRole("button", { name: "More actions for Query playbook for 2026.pdf" }).click();
  await page.getByRole("menuitem", { name: "Remove from list…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Remove from list" }).click();
  await expect(page.getByRole("button", { name: "Try again: Query playbook for 2026.pdf" })).toHaveCount(0);
});

test("a copy of the platform shows how it changed", async ({ page }) => {
  await open(page, "/admin/audit/health");
  await expect(page.getByText("Memory almost full")).toBeVisible();
  await page.getByRole("button", { name: /^Show charts for .*9wlzt$/ }).click();
  await expect(page.locator('[data-slot="chart"] svg').first()).toBeVisible();
});

test("numbers that do not come leave the rest of the page", async ({ page }) => {
  await page.addInitScript(() => {
    const real = window.fetch;
    window.fetch = (input, init) => (String(input instanceof Request ? input.url : input).includes("/dashboard/mcp") ? Promise.resolve(new Response("{}", { status: 503 })) : real(input, init));
  });
  await open(page);
  await expect(page.getByText("The call data could not be loaded")).toBeVisible({ timeout: 20_000 });
  await expect(attention(page)).toBeVisible();
  await tab(page, "Events").click();
  await expect(page.getByRole("table")).toBeVisible();
});

test("addresses of the earlier Dashboard open the same tab", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/admin#health");
  await expect(page).toHaveURL(/\/admin\/audit\/health$/);
  await page.goto("/portal/admin/audit?channel=ops-alerts#delivery");
  await expect(page).toHaveURL(/\/admin\/audit\/delivery\?/);
  await expect(page.getByRole("button", { name: "Remove Channel: ops-alerts" })).toBeVisible();
});

test.describe("on a phone", () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  test("nothing is wider than the screen, on any tab", async ({ page }) => {
    for (const path of ["/admin", "/admin/audit/api", "/admin/audit/health", "/admin/audit/indexing", "/admin/audit/events", "/admin/audit/delivery"]) {
      await open(page, path);
      await expect(attention(page)).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), path).toBeLessThanOrEqual(0);
    }
  });
});
