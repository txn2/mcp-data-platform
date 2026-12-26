import { expect, test, type Page } from "@playwright/test";

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; test/acceptance/issue_2579_test.go sets it`);
  return v;
}

const IDP_LOGIN = /\/realms\/[^/]+\/(protocol\/openid-connect\/auth|login-actions)/;

/** violations collects what Chromium logs when a Content Security Policy blocks something. */
function violations(page: Page): string[] {
  const seen: string[] = [];
  page.on("console", (m) => {
    if (/content security policy/i.test(m.text())) seen.push(m.text());
  });
  return seen;
}

async function fillIdpForm(page: Page): Promise<void> {
  await page.waitForURL(IDP_LOGIN);
  await page.locator("#username").fill(env("SITE_SIGNIN_EMAIL"));
  await page.locator("#password").fill(env("SITE_SIGNIN_PASSWORD"));
  await page.locator("#kc-login").click();
}

async function signInToPortal(page: Page): Promise<void> {
  await page.goto("/portal/auth/login");
  await fillIdpForm(page);
  await page.waitForURL(/\/portal\//);
}

test("criterion 1: someone signed in to the portal arrives at the requested path with no click", async ({ page }) => {
  const seen = violations(page);
  await signInToPortal(page);
  const target = `${env("SITE_SIGNIN_OPEN_URL")}/?from=criterion1`;

  await page.goto(target);

  await expect(page.locator("h1")).toHaveText("signin2579");
  expect(page.url()).toBe(target);
  expect(seen, "a policy blocked part of the sign-in").toEqual([]);
});

test("criterion 2: someone not signed in goes through the login and arrives at the requested path", async ({ page }) => {
  const seen = violations(page);
  const target = `${env("SITE_SIGNIN_OPEN_URL")}/?from=criterion2`;

  await page.goto(target);
  await fillIdpForm(page);

  await page.waitForURL(target);
  await expect(page.locator("h1")).toHaveText("login2579");
  expect(seen, "a policy blocked part of the sign-in").toEqual([]);
});

test("criterion 3: someone with no access sees the page, can ask for access, and Use another account asks for the sign-in again", async ({ page }) => {
  const seen = violations(page);
  await signInToPortal(page);

  await page.goto(env("SITE_SIGNIN_CLOSED_URL"));
  await expect(page.getByRole("heading", { name: "You do not have access to this site" })).toBeVisible();

  await page.getByRole("textbox", { name: /Message/ }).fill("For the launch.");
  await page.getByRole("button", { name: "Request access" }).click();
  await expect(page.getByRole("heading", { name: "Request sent" })).toBeVisible();
  await page.goto(env("SITE_SIGNIN_CLOSED_URL"));
  await expect(page.getByRole("heading", { name: "Your request is pending" })).toBeVisible();

  // The session at the provider is not enough: it asks who signs in. The
  // provider counts whole seconds since the sign-in, so one has to pass.
  await page.waitForTimeout(2000);
  await page.getByRole("link", { name: "Use another account" }).click();
  await page.waitForURL(IDP_LOGIN);
  expect(seen, "a policy blocked asking, or the sign-in").toEqual([]);
});

test("criterion 4: the Sign in link on the page a form post gets signs in", async ({ page, context }) => {
  const seen = violations(page);
  await signInToPortal(page);
  const site = env("SITE_SIGNIN_OPEN_URL");
  await page.goto(`${site}/`);
  await expect(page.locator("h1")).toHaveText("link2579");

  // The site's cookie has gone, as it does after an hour, and a form on the
  // page posts; a POST cannot be carried across a redirect.
  await context.clearCookies({ name: "site_viewer", domain: new URL(site).hostname });
  await page.evaluate(() => {
    const f = document.createElement("form");
    f.method = "post";
    f.action = "/";
    document.body.appendChild(f);
    f.submit();
  });
  await expect(page.getByRole("heading", { name: "Sign in to continue" })).toBeVisible();

  await page.getByRole("link", { name: "Sign in" }).click();

  await page.waitForURL(`${site}/`);
  await expect(page.locator("h1")).toHaveText("link2579");
  expect(seen, "a policy blocked the sign-in").toEqual([]);
});

test("access panel: the portal grants and revokes with the email out of the path", async ({ page }) => {
  const site = env("SITE_ACCESS_SITE");
  const email = env("SITE_ACCESS_EMAIL");
  const accessPath = `/api/v1/portal/sites/${site}/access`;

  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("SITE_ACCESS_API_KEY"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  // The key is kept for this tab only once it has been validated.
  await expect(key).toHaveCount(0);
  await page.goto(`/portal/sites/${site}/access`);

  await page.getByRole("button", { name: "Share…" }).click();
  const dialog = page.getByRole("dialog");
  const box = dialog.getByRole("combobox", { name: /^People and personas/ });
  await box.fill(email);
  await dialog.getByRole("option", { name: new RegExp(email.replace(/[.+]/g, "\\$&")) }).first().click();
  const dev = dialog.getByRole("checkbox", { name: /^dev/ });
  if (!(await dev.isChecked())) await dev.check();
  const share = page.waitForRequest((r) => r.method() === "POST" && new URL(r.url()).pathname === `${accessPath}/share`);
  await dialog.getByRole("button", { name: "Share", exact: true }).click();
  expect((await share).postDataJSON()).toMatchObject({ emails: [email], level: "view", environments: expect.arrayContaining(["dev"]) });
  // No one has signed in at this address, so the answer says that the access
  // waits for the first sign-in, and stays open until Done (#3139).
  const answer = page.getByRole("dialog");
  await expect(answer).toContainText(email);
  await answer.getByRole("button", { name: "Done" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  const row = page.getByRole("listitem").filter({ hasText: email });
  await expect(row).toBeVisible();

  const remove = page.waitForRequest((r) => r.method() === "POST" && new URL(r.url()).pathname === `${accessPath}/remove`);
  await row.getByRole("button", { name: /^More actions for/ }).click();
  await page.getByRole("menuitem", { name: /^Remove access/ }).click();
  // Removing someone asks first, naming them (#3550).
  const question = page.getByRole("dialog");
  await expect(question).toContainText(email);
  await question.getByRole("button", { name: "Remove access", exact: true }).click();
  expect((await remove).postDataJSON()).toMatchObject({ email });
  await expect(row).toHaveCount(0);
});
