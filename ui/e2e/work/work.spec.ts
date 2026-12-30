import { expect, test, type Page } from "@playwright/test";

// The page Work (#3709), as a person with two open work items in one project: one
// two days late, and "Collect ideas" without a due date.
// test/acceptance/issue_3709_test.go makes them and runs the cases.
//
// WORK_BASE_URL is the portal's origin and WORK_API_KEY the person's key.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3709_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("WORK_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

const main = (page: Page) => page.getByRole("main");
const item = (page: Page, title: string) => main(page).getByRole("link", { name: title, exact: true });

/** Nothing reaches past the side of the window. */
const fits = (page: Page) => expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("the old address and Home lead to My work, and the bar shows what is late", async ({ page }) => {
  await page.goto("/portal/feedback#work");
  await expect(page).toHaveURL(/\/portal\/work#my-work$/);
  await expect(item(page, "Order the tills")).toBeVisible();
  await expect(item(page, "Collect ideas")).toBeVisible();
  await expect(page.getByRole("tab", { name: /^My work ?2$/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Work ?, 1 work item overdue or due today$/ })).toBeVisible();

  await page.goto("/portal/");
  await page.getByRole("region", { name: "My work" }).getByRole("link", { name: "All my work", exact: true }).click();
  await expect(page).toHaveURL(/\/portal\/work#my-work$/);
});

test("each view fits a phone, a laptop and a wide window", async ({ page }) => {
  for (const [width, height] of [[390, 844], [1440, 900], [1920, 1080]] as const) {
    await page.setViewportSize({ width, height });
    for (const at of ["my-work", "summary", "all-work"]) {
      await page.goto(`/portal/work#${at}`);
      await expect(main(page).getByRole(at === "summary" ? "table" : "link").first()).toBeVisible();
      await fits(page);
    }
  }
});

test("two items are given a due date in one step", async ({ page }) => {
  await page.goto("/portal/work#all-work");
  for (const title of ["Order the tills", "Collect ideas"]) await main(page).getByRole("listitem").filter({ has: page.getByRole("link", { name: title, exact: true }) }).getByRole("checkbox").check();
  const bar = page.getByRole("region", { name: "Change the selected items" });
  await expect(bar).toContainText("2 selected");
  await bar.getByRole("button", { name: "Due date", exact: true }).click();
  await page.getByRole("button", { name: "Tomorrow", exact: true }).click();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("2 items due tomorrow")).toBeVisible();
  await expect(bar).toHaveCount(0);
});
