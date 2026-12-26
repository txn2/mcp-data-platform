import { expect, test, type Page } from "@playwright/test";

// #2902: an administrator opens a person in Admin > Users and adds a role an
// automation is shared with. test/acceptance/issue_2902_test.go makes the
// person and the automation granted to the role.
//
// PEOPLE_BASE_URL is the portal's origin, PEOPLE_API_KEY an administrator's
// key, PEOPLE_PERSON the person's address, PEOPLE_ROLE the role and
// PEOPLE_AUTOMATION the automation's name.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2902_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

test("it says what a role gives before Add, and refuses the reserved prefix", async ({ page }) => {
  await signInWithKey(page);
  await page.goto(`/portal/admin/users/${encodeURIComponent(env("PEOPLE_PERSON"))}`);
  await page.getByRole("button", { name: "Add a role" }).click();
  const dialog = page.getByRole("dialog", { name: "Add role" });
  const field = dialog.getByRole("combobox", { name: /^Role/ });

  await field.click();
  await field.fill("platform-persona:admin");
  await expect(page.getByText(/A role can contain letters, numbers/)).toBeVisible();
  await expect(page.getByRole("option", { name: "platform-persona:admin" })).toHaveCount(0);

  await field.fill(env("PEOPLE_ROLE"));
  await page.getByRole("option", { name: env("PEOPLE_ROLE") }).first().click();
  await expect(dialog).toContainText("Assigns no persona");
  await expect(dialog).toContainText(`Gives access to run ${env("PEOPLE_AUTOMATION")}.`);
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  const line = page.getByRole("list", { name: "Added in the portal" }).getByRole("listitem").filter({ hasText: env("PEOPLE_ROLE") });
  await expect(line).toContainText("Added by");
});
