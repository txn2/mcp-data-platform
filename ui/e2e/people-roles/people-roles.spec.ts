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
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
}

test("the dialog names what a role reaches before Add, and refuses the reserved prefix", async ({ page }) => {
  await signInWithKey(page);
  await page.goto(`/portal/admin/users/${encodeURIComponent(env("PEOPLE_PERSON"))}`);
  const card = page.getByTestId("roles-card");
  await expect(card).toContainText("No roles assigned here.");
  await card.getByRole("button", { name: "Add role" }).click();
  const dialog = page.getByRole("dialog");
  const add = dialog.getByRole("button", { name: "Add role" });

  await dialog.getByLabel("Role").fill("platform-persona:admin");
  await expect(dialog.getByTestId("role-refused")).toContainText("use Manage personas");
  await expect(add).toBeDisabled();

  await dialog.getByLabel("Role").fill(env("PEOPLE_ROLE"));
  const reaches = dialog.getByTestId("role-reaches");
  await expect(reaches).toContainText(`1 automation shared with this role: ${env("PEOPLE_AUTOMATION")}`);
  await expect(reaches).toContainText("personas are assigned here, so roles don't choose them");
  await expect(add).toBeEnabled();
  await add.click();
  await expect(dialog).toHaveCount(0);
  await expect(card).toContainText(env("PEOPLE_ROLE"));
  await expect(card).toContainText("Added by");
});
