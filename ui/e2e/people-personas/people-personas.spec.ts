import { expect, test, type Page } from "@playwright/test";

// #3561: an administrator assigns a persona to somebody their identity
// provider already gives one, reads both on their page, and takes the
// assigned one away. test/acceptance/issue_3561_test.go makes the people.
//
// PEOPLE_BASE_URL is the portal's origin, PEOPLE_API_KEY an administrator's
// key, PEOPLE_VERIFIED and PEOPLE_UNVERIFIED two people's addresses,
// PEOPLE_ROLE the identity provider role both hold, PEOPLE_FROM_ROLE the name
// of the persona it gives and PEOPLE_ASSIGN the name of the one assigned.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3561_test.go`);
  return v;
}

async function open(page: Page, email: string): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
  await page.goto(`/portal/admin/users/${encodeURIComponent(email)}`);
}

test("an assigned persona is added to the identity provider's, and removing it leaves that one", async ({ page }) => {
  await open(page, env("PEOPLE_VERIFIED"));
  const card = page.getByTestId("personas-card");
  const line = (persona: string) => card.getByRole("listitem").filter({ hasText: persona });
  await expect(line(env("PEOPLE_FROM_ROLE"))).toContainText(`Identity provider role ${env("PEOPLE_ROLE")}`);

  await card.getByRole("button", { name: "Manage personas" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Assigned personas are added to what the identity provider grants");
  await expect(dialog).toContainText("To take access away from someone, use No access on their page.");
  await expect(dialog).not.toContainText("stop applying");
  await expect(dialog.getByTestId("from-identity-provider")).toContainText(env("PEOPLE_FROM_ROLE"));
  await dialog.getByRole("checkbox", { name: env("PEOPLE_ASSIGN") }).check();
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toHaveCount(0);

  await expect(line(env("PEOPLE_FROM_ROLE"))).toContainText("Identity provider role");
  await expect(line(env("PEOPLE_ASSIGN"))).toContainText("Assigned by");
  await expect(card).toContainText("has everything any of these allows");
  await expect(card).not.toContainText("Not applied");

  await card.getByRole("button", { name: "Remove assigned personas" }).click();
  const question = page.getByRole("alertdialog").or(page.getByRole("dialog"));
  await expect(question).toContainText(`keeps ${env("PEOPLE_FROM_ROLE")}, from the identity provider`);
  await question.getByRole("button", { name: "Remove assigned personas" }).click();
  await expect(line(env("PEOPLE_ASSIGN"))).toHaveCount(0);
  await expect(line(env("PEOPLE_FROM_ROLE"))).toHaveCount(1);
});

test("an unverified address shows the assigned persona as not applied and says why", async ({ page }) => {
  const email = env("PEOPLE_UNVERIFIED");
  await open(page, email);
  const card = page.getByTestId("personas-card");
  await expect(card.getByRole("listitem").filter({ hasText: env("PEOPLE_ASSIGN") })).toContainText("Not applied");
  await expect(card.getByRole("listitem").filter({ hasText: env("PEOPLE_FROM_ROLE") })).not.toContainText("Not applied");
  await expect(card.getByTestId("assigned-not-applied")).toContainText(`did not say that ${email} is verified`);

  await page.goto(`/portal/admin/users`);
  await page.getByRole("searchbox", { name: "Search people" }).fill(email);
  await expect(page.getByRole("row").filter({ hasText: email })).toContainText("1 assigned, not applied: address not verified");
});
