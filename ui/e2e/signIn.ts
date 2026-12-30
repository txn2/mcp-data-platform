import { expect, type Page } from "@playwright/test";

/** A variable test/acceptance sets for the case it runs. */
export function given(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance`);
  return v;
}

/** Signs in with the key test/acceptance gives, PORTAL_API_KEY. */
export async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(given("PORTAL_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}
