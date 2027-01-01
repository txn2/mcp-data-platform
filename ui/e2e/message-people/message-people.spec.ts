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
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("MSG_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

test.beforeEach(({ page }) => signIn(page));

test("the run page lists who it was sent to", async ({ page }) => {
  await page.goto(env("MSG_RUN_PATH"));
  await expect(page.getByRole("heading", { name: "Messages" })).toBeVisible();
  await expect(page.getByText("To 2 people, all in their Inbox")).toBeVisible();
  // By name, as every list of the portal names a person (#3584).
  const reader = page.getByRole("listitem").filter({ hasText: env("MSG_READER") });
  await expect(reader).toBeVisible();
  // Nobody had to be given access: both could open the report before.
  await expect(reader).not.toContainText("This run gave them access to the file");
  await page.getByRole("link", { name: env("MSG_TITLE") }).first().click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("MSG_ASSET")}`));
});

test("the Inbox shows who sent it, and opens the report", async ({ page }) => {
  await page.goto("/portal/feedback#notifications");
  const item = page.getByRole("listitem").filter({ hasText: `sent you “${env("MSG_TITLE")}` }).first();
  await expect(item).toContainText(`from the automation ${env("MSG_SCRIPT")}`);
  await expect(item).toContainText("Message");
  await item.getByRole("link").first().click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${env("MSG_ASSET")}`));
});

test("Settings offers the choice for messages", async ({ page }) => {
  await page.goto("/portal/settings");
  const emails = page.locator("#emails");
  await expect(emails.getByText("Messages", { exact: true })).toBeVisible();
  await expect(emails.getByText("A person or an automation sends you a message or report.")).toBeVisible();
});

test("an administrator lets a persona message people", async ({ page }) => {
  await page.goto(`/portal/admin/personas/${encodeURIComponent(env("MSG_PERSONA"))}/portal`);
  const messages = page.getByRole("switch", { name: "Message people" });
  await expect(messages).not.toBeChecked();
  await messages.click();
  const unsaved = page.getByRole("region", { name: "Unsaved changes" });
  await expect(unsaved).toContainText("Message people");
  await unsaved.getByRole("button", { name: "Save" }).click();
  await expect(unsaved).toHaveCount(0);
  await page.reload();
  await expect(messages).toBeChecked();
});
