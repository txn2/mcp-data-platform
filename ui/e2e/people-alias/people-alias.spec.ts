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
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("PEOPLE_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

test("it says what comes with the address before Add, and refuses one that somebody signs in with", async ({ page }) => {
  await signInWithKey(page);
  await page.goto(`/portal/admin/users/${encodeURIComponent(env("PEOPLE_PERSON"))}`);
  await page.getByRole("button", { name: "Add an email address" }).click();
  const dialog = page.getByRole("dialog", { name: "Add email address" });
  const field = dialog.getByRole("combobox", { name: /^Email address/ });
  const choose = async (address: string) => {
    await field.click();
    await field.fill(address);
    await page.getByRole("option", { name: address }).first().click();
  };

  await choose(env("PEOPLE_SIGNED_IN"));
  await expect(dialog).toContainText("This address is used to sign in");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toBeVisible();

  await dialog.getByRole("button", { name: env("PEOPLE_SIGNED_IN") }).click();
  await choose(env("PEOPLE_ALIAS"));
  await expect(dialog).toContainText("Already shared with this address: 1 shared item and 1 saved view.");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Email addresses" }).getByText(env("PEOPLE_ALIAS"))).toBeVisible();
});
