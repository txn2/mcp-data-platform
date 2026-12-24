import { expect, test, type Page } from "@playwright/test";

// #3045: the DNS instructions in the portal, against two sites and a saved
// text test/acceptance/issue_3045_test.go makes. The text carries a script
// element, an image with an error handler and a javascript: link, each of
// which would set window.__dns.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3045_test.go`);
  return v;
}

async function signIn(page: Page, keyName: string): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env(keyName));
  await page.getByRole("button", { name: "Sign in with the key" }).click();
  await expect(key).toHaveCount(0);
}

const panel = (page: Page) => page.getByRole("region", { name: "DNS instructions" });

/** expectInert checks the hostile parts of the text reached the page as nothing that runs. */
async function expectInert(page: Page): Promise<void> {
  const region = panel(page).first();
  await expect(region.locator("script, img")).toHaveCount(0);
  for (const href of await region.locator("a").evaluateAll((as) => as.map((a) => a.getAttribute("href") ?? ""))) {
    expect(href.toLowerCase()).not.toContain("javascript:");
  }
  expect(await page.evaluate(() => (window as unknown as { __dns?: number }).__dns)).toBeUndefined();
}

test("a site's manager reads them on the Domains tab and in Add domain", async ({ page }) => {
  await signIn(page, "DNS_OWNER_KEY");
  for (const site of [env("DNS_SITE_EMPTY"), env("DNS_SITE")]) {
    await page.goto(`/portal/sites/${site}/domains`);
    await expect(panel(page)).toContainText(env("DNS_TARGET"));
    await expectInert(page);
    await page.getByRole("button", { name: "Add domain" }).click();
    await expect(page.getByRole("dialog").getByRole("region", { name: "DNS instructions" })).toContainText(env("DNS_TARGET"));
  }
});

test("someone who only views the site does not see them", async ({ page }) => {
  await signIn(page, "DNS_VIEWER_KEY");
  await page.goto(`/portal/sites/${env("DNS_SITE")}/domains`);
  await expect(page.getByRole("link", { name: env("DNS_DOMAIN") })).toBeVisible();
  await expect(page.getByText(env("DNS_TARGET"))).toHaveCount(0);
  await expect(page.getByText("DNS instructions")).toHaveCount(0);
});

test("an administrator reads them on Admin Domains, its dialog and the setting", async ({ page }) => {
  await signIn(page, "DNS_ADMIN_KEY");
  await page.goto("/portal/admin/domains");
  await expect(panel(page)).toContainText(env("DNS_TARGET"));
  await expectInert(page);
  await page.getByRole("button", { name: "Add domain" }).click();
  await expect(page.getByRole("dialog").getByRole("region", { name: "DNS instructions" })).toContainText(env("DNS_TARGET"));

  await page.goto("/portal/admin/settings/sites");
  await expect(page.getByLabel("DNS instructions", { exact: true })).toHaveValue(new RegExp(env("DNS_TARGET").replace(/\./g, "\\.")));
  const field = page.getByTestId("dns-instructions");
  await field.getByRole("button", { name: "Preview" }).click();
  await expect(field.getByText(env("DNS_TARGET"))).toBeVisible();
  await expect(field.locator("script, img")).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { __dns?: number }).__dns)).toBeUndefined();
});

test("with none saved only an administrator is linked to the setting", async ({ page }) => {
  await signIn(page, "DNS_OWNER_KEY");
  await page.goto(`/portal/sites/${env("DNS_SITE")}/domains`);
  await expect(page.getByRole("link", { name: env("DNS_DOMAIN") })).toBeVisible();
  await expect(page.getByText("DNS instructions")).toHaveCount(0);
});

test("with none saved an administrator follows the link", async ({ page }) => {
  await signIn(page, "DNS_ADMIN_KEY");
  for (const path of ["/portal/admin/domains", `/portal/sites/${env("DNS_SITE")}/domains`]) {
    await page.goto(path);
    await page.getByRole("link", { name: "Add DNS instructions" }).click();
    await expect(page).toHaveURL(/\/admin\/settings\/sites$/);
    await expect(page.getByLabel("DNS instructions", { exact: true })).toBeVisible();
  }
});
