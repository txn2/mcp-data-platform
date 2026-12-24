import { expect, type Page } from "@playwright/test";

/** env is a value the Go criterion running this suite set. */
export function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3047_test.go and issue_3048_test.go`);
  return v;
}

/** PHONE is the width a phone gives the portal. */
export const PHONE = { width: 390, height: 844 };

export async function signInWithKey(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("PROJECT_API_KEY"));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(key).toHaveCount(0);
}

/** fitsTheScreen fails when the page itself scrolls sideways. */
export async function fitsTheScreen(page: Page): Promise<void> {
  const wide = await page.evaluate(() =>
    [document.documentElement, document.body, ...Array.from(document.querySelectorAll("main"))]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.tagName.toLowerCase()} ${el.scrollWidth}>${el.clientWidth}`),
  );
  expect(wide).toEqual([]);
}
