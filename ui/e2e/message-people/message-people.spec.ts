import { expect, test, type Page } from "@playwright/test";

// #3044: messages to people in the portal, against the persona, the asset and
// the run test/acceptance/issue_3044_test.go makes. The administrator signed
// in here owns the automation and is one of the two people it names.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3044_test.go`);
  return v;
}

async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("MSG_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
}

test.beforeEach(({ page }) => signIn(page));

test("the run page lists who it was sent to", async ({ page }) => {
  await page.goto(env("MSG_RUN_PATH"));
  const message = page.getByTestId("run-message");
  await expect(message).toContainText("Sent to 2 people");
  const row = message.getByRole("row").filter({ hasText: env("MSG_READER") });
  await expect(row).toContainText("In Inbox");
  await expect(row).toContainText("Already had access");
  await message.getByRole("button", { name: env("MSG_TITLE") }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("MSG_ASSET")}`));
});

test("the Inbox shows who sent it, and opens the report", async ({ page }) => {
  await page.goto("/portal/feedback#notifications");
  const item = page.getByRole("listitem").filter({ hasText: `sent you ${env("MSG_TITLE")}` }).first();
  await expect(item).toContainText(`from the automation ${env("MSG_SCRIPT")}`);
  await expect(item).toContainText("Message");
  await item.getByText("Open report").click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("MSG_ASSET")}`));
});

test("Settings offers the choice for messages", async ({ page }) => {
  await page.goto("/portal/settings");
  await expect(page.getByText("Messages", { exact: true })).toBeVisible();
  await expect(page.getByText("Someone, or their automation, sends you a message or a report.")).toBeVisible();
});

test("an administrator lets a persona message people", async ({ page }) => {
  await page.goto(`/portal/admin/personas?persona=${env("MSG_PERSONA")}`);
  const box = page.getByRole("checkbox", { name: /^Message people/ });
  await expect(box).not.toBeChecked();
  await box.check();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("button", { name: "Saved" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("checkbox", { name: /^Message people/ })).toBeChecked();
});
