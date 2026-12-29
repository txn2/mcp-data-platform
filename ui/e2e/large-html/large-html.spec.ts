import { expect, test, type Page } from "@playwright/test";

// test/acceptance/issue_3704_test.go runs these. LARGE_HTML_CASES holds the
// pages: where each is, whether a person signs in to see it, and either what
// the document's own script writes or what the page says instead of it.

interface Case {
  name: string;
  path: string;
  /** Opened without signing in: a shared page. */
  open?: boolean;
  /** What the script in the document writes once it ran. */
  drawn?: string;
  /** What the page says in place of the document. */
  says?: string;
  /** Why its text cannot be edited, on the button for it. */
  edit?: string;
}

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance`);
  return v;
}

async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("LARGE_HTML_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(key).toHaveCount(0);
}

test("each page shows the document, or says why not", async ({ browser }) => {
  const cases = JSON.parse(env("LARGE_HTML_CASES")) as Case[];
  expect(cases.length).toBeGreaterThan(0);
  // An access key is kept for one tab, so each case signs in for itself and a
  // shared page is opened by somebody who never did.
  for (const c of cases) {
    const context = await browser.newContext();
    const page = await context.newPage();
    if (!c.open) await signIn(page);
    const from = Date.now();
    await page.goto(c.path);
    if (c.drawn) {
      await expect(page.frameLocator("iframe").first().locator("#drawn"), c.name).toHaveText(c.drawn);
      console.log(`${c.name}: drawn ${Date.now() - from} ms after it was opened`);
    }
    if (c.says) {
      await expect(page.getByText(c.says), c.name).toBeVisible();
      await expect(page.locator("iframe"), c.name).toHaveCount(0);
      await expect(page.getByRole("button", { name: /Download/ }).or(page.getByRole("link", { name: /Download/ })).first(), c.name).toBeVisible();
    }
    if (c.edit) {
      const edit = page.getByRole("button", { name: /^Edit (HTML|text)$/ });
      await expect(edit, c.name).toHaveAttribute("aria-disabled", "true");
      await expect(edit, c.name).toHaveAccessibleDescription(c.edit);
    }
    await context.close();
  }
});
