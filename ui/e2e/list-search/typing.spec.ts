import { expect, test, type Page } from "@playwright/test";

// test/acceptance/issue_3696_test.go runs these. LISTS_BASE_URL is the portal's
// origin, LISTS_API_KEY an administrator's key, and LISTS_WORDS two words that
// name one asset.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance`);
  return v;
}

async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("LISTS_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

const box = (page: Page) => page.locator('main input[aria-label^="Search"]').first();

const LISTS = ["assets", "resources", "collections", "prompts", "automations", "sites", "admin/users"];

test("two words stay as typed in every list", async ({ page }) => {
  await signIn(page);
  for (const list of LISTS) {
    await page.goto(`/portal/${list}`);
    await box(page).click();
    await page.keyboard.type("client search", { delay: 60 });
    await expect(box(page), list).toHaveValue("client search");
    await page.waitForTimeout(700);
    await expect(box(page), `${list}, once the list has answered`).toHaveValue("client search");
  }
});

test("a space sends nothing, the list matches, and a reload keeps the words", async ({ page }) => {
  const [first, second] = env("LISTS_WORDS").split(" ") as [string, string];
  await signIn(page);
  await page.goto("/portal/assets");
  await box(page).click();
  await page.keyboard.type(first, { delay: 40 });
  await page.waitForTimeout(1500);
  const asked: string[] = [];
  page.on("request", (r) => { if (r.url().includes(`=${encodeURIComponent(first)}`)) asked.push(r.url()); });
  await page.keyboard.press("Space");
  await page.waitForTimeout(1500);
  expect(asked, "requests a space after the word sent").toEqual([]);
  await page.keyboard.type(second, { delay: 40 });
  await expect(page.getByText(`${first} ${second}`).first()).toBeVisible();
  await page.reload();
  await expect(box(page)).toHaveValue(`${first} ${second}`);
  await expect(page.getByText(`${first} ${second}`).first()).toBeVisible();
});
