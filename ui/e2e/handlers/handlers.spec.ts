import { expect, test, type Page } from "@playwright/test";

// #2435: the Automations list narrows by what starts an automation and
// says it on each row, and an owner adds a second schedule from the Handlers
// part of a script and sees both.
//
// HANDLERS_BASE_URL is the portal's origin and HANDLERS_API_KEY the key of
// the person who owns the scripts the acceptance file made: HANDLERS_TAG is
// the prefix their names share, HANDLERS_SCHEDULED, HANDLERS_BOTH and
// HANDLERS_NONE the names of a script with a schedule, one with a form and a
// schedule, and one with no handler, and HANDLERS_SCRIPT_ID the script whose
// Handlers part the last case adds a schedule in.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("HANDLERS_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

/** The bar has no room for every filter at this width, so they are behind one button. */
async function chooseType(page: Page, label: string): Promise<void> {
  await page.getByRole("button", { name: /^(More filters|Filters)$/ }).click();
  const filters = page.getByRole("dialog", { name: "Filters" });
  await filters.getByRole("group", { name: "Started by" }).getByRole("checkbox", { name: new RegExp(`^${label}`) }).check();
  await filters.getByRole("button", { name: /^Show / }).click();
  await expect(filters).toHaveCount(0);
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
  await page.goto("/portal/automations");
  await page.getByRole("searchbox", { name: "Search automations" }).fill(env("HANDLERS_TAG"));
});

test("criterion 1: Schedule lists exactly the scripts with a schedule handler", async ({ page }) => {
  await chooseType(page, "Schedule");
  await expect(page.getByText(env("HANDLERS_SCHEDULED")).first()).toBeVisible();
  await expect(page.getByText(env("HANDLERS_BOTH")).first()).toBeVisible();
  await expect(page.getByText(env("HANDLERS_NONE"))).toHaveCount(0);
});

test("criterion 2: a script with no handler appears under Only by hand", async ({ page }) => {
  await chooseType(page, "Only by hand");
  await expect(page.getByText(env("HANDLERS_NONE")).first()).toBeVisible();
  await expect(page.getByText(env("HANDLERS_SCHEDULED"))).toHaveCount(0);
});

test("criterion 3: a form and a schedule are both said, and both filters find it", async ({ page }) => {
  const row = page.getByRole("row").filter({ hasText: env("HANDLERS_BOTH") });
  await expect(row).toContainText("and 1 other way");
  await chooseType(page, "Form");
  await expect(page.getByText(env("HANDLERS_BOTH")).first()).toBeVisible();
  await expect(page.getByText(env("HANDLERS_SCHEDULED"))).toHaveCount(0);
});

test("criterion 4: the owner adds a second schedule from the Handlers part and sees both", async ({ page }) => {
  await page.goto(`/portal/automations/${env("HANDLERS_SCRIPT_ID")}/handlers`);
  const each = page.getByRole("switch", { name: /, on or off$/ });
  await expect(each).toHaveCount(1);
  await page.getByRole("button", { name: "Add handler…" }).click();
  await page.getByRole("menuitem", { name: /^Schedule/ }).click();
  await page.getByRole("button", { name: "Add schedule" }).click();
  await expect(each).toHaveCount(2);
});
