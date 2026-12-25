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
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(key).toHaveCount(0);
  await page.goto(`/portal/admin/users/${encodeURIComponent(email)}`);
}

test("a persona added by hand is besides the one of the role, and removing it leaves that one", async ({ page }) => {
  await open(page, env("PEOPLE_VERIFIED"));
  const line = (persona: string) => page.getByRole("list", { name: "Personas", exact: true }).getByRole("listitem").filter({ hasText: persona });
  await expect(line(env("PEOPLE_FROM_ROLE"))).toContainText(`By the role ${env("PEOPLE_ROLE")}`);

  await page.getByRole("button", { name: "Add personas" }).click();
  const dialog = page.getByRole("dialog", { name: "Add personas" });
  await expect(dialog).toContainText("They keep what they have now.");
  const field = dialog.getByRole("combobox", { name: /^Personas/ });
  await field.click();
  await field.fill(env("PEOPLE_ASSIGN"));
  await page.getByRole("option", { name: env("PEOPLE_ASSIGN") }).first().click();
  await page.keyboard.press("Escape");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toHaveCount(0);

  await expect(line(env("PEOPLE_FROM_ROLE"))).toContainText("By the role");
  await expect(line(env("PEOPLE_ASSIGN"))).toContainText("Added by");
  await expect(page.getByText("They can do everything that one of the personas allows.")).toBeVisible();
  await expect(page.getByRole("list", { name: "Personas that do not count" })).toHaveCount(0);

  await page.getByRole("button", { name: `Remove the persona ${env("PEOPLE_ASSIGN")}` }).click();
  const question = page.getByRole("dialog", { name: /^Remove the persona/ });
  await question.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(line(env("PEOPLE_ASSIGN"))).toHaveCount(0);
  await expect(line(env("PEOPLE_FROM_ROLE"))).toHaveCount(1);
});

test("a persona added for an address that is not confirmed does not count, and the page says why", async ({ page }) => {
  await open(page, env("PEOPLE_UNVERIFIED"));
  const waiting = page.getByRole("list", { name: "Personas that do not count" }).getByRole("listitem");
  await expect(waiting.filter({ hasText: env("PEOPLE_ASSIGN") })).toContainText("Does not count");
  await expect(page.getByRole("list", { name: "Personas", exact: true })).toContainText(env("PEOPLE_FROM_ROLE"));
  await expect(page.getByText("The sign-in system does not confirm the email address.")).toBeVisible();
});
