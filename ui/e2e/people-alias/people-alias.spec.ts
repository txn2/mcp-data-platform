import { expect, test, type Page } from "@playwright/test";

// #2894: an administrator opens a person in Admin > Users and adds an address
// that has things shared to it. test/acceptance/issue_2894_test.go makes the
// person, shares an asset and a saved view to the address, and names a second
// address someone signed in with.
//
// PEOPLE_BASE_URL is the portal's origin, PEOPLE_API_KEY an administrator's
// key, PEOPLE_PERSON the person's address, PEOPLE_ALIAS the shared-to
// address and PEOPLE_SIGNED_IN the address someone signed in with.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2894_test.go`);
  return v;
}

async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.locator('input[placeholder="X-API-Key"]');
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in with API key" }).click();
  await expect(key).toHaveCount(0);
}

test("the dialog shows what moves before Add, and refuses a signed-in address", async ({ page }) => {
  await signInWithKey(page);
  await page.goto(`/portal/admin/users/${encodeURIComponent(env("PEOPLE_PERSON"))}`);
  await page.getByRole("button", { name: "Add address" }).click();
  const dialog = page.getByRole("dialog");
  const add = dialog.getByRole("button", { name: "Add address" });

  await dialog.getByLabel("Address").fill(env("PEOPLE_SIGNED_IN"));
  await expect(dialog.getByTestId("address-refused")).toContainText("Someone signed in with it");
  await expect(add).toBeDisabled();

  await dialog.getByLabel("Address").fill(env("PEOPLE_ALIAS"));
  const moves = dialog.getByTestId("address-moves");
  await expect(moves).toContainText("when added");
  await expect(moves).toContainText("1 item shared to this address");
  await expect(moves).toContainText("1 saved view shared to this address");
  await expect(add).toBeEnabled();
  await add.click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText(env("PEOPLE_ALIAS"))).toBeVisible();
});
