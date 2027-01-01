import { createHash, randomBytes } from "node:crypto";
import { test, expect, type Page } from "@playwright/test";

// #3720: the pages the desktop app needs, and the portal inside the app. The Go
// criterion that runs a case supplies the environment below.
const env = (name: string): string => {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3720_test.go`);
  return v;
};

const SIGNED_OUT = "Sign in with your work account";
const ENDED = "Your session has expired";
const SESSION = "mcp_session";
const APP = { "X-Plexara-Desktop": "1" };

/** Signs in on Keycloak's own form. */
async function signInAtIdP(page: Page) {
  await page.locator("#username").fill(env("DESKTOP_APP_USER"));
  await page.locator("#password").fill(env("DESKTOP_APP_PASSWORD"));
  await page.locator("#kc-login").click();
}

/** The start of a sign-in, as the app opens it in the browser, up to the question. */
async function begin(page: Page) {
  const [verifier, state] = [randomBytes(32).toString("base64url"), randomBytes(16).toString("base64url")];
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  await page.goto(`/portal/auth/desktop?${new URLSearchParams({ state, code_challenge: challenge, device: "laptop-of-3720" })}`);
  await signInAtIdP(page);
  await expect(page.getByRole("heading", { name: /^Sign in to Plexara Desktop as Ana/ })).toBeVisible();
  return { verifier, state };
}

/** What the app is opened with after a yes. */
async function yes(page: Page): Promise<URL> {
  await page.getByRole("button", { name: "Continue" }).click();
  const open = page.getByRole("link", { name: "Open Plexara Desktop" });
  await expect(open).toBeVisible();
  return new URL((await open.getAttribute("href"))!);
}

test("the setup page opens signed out", async ({ page }) => {
  await page.goto("/portal/desktop");
  await expect(page.getByRole("heading", { name: "Download and install the app" })).toBeVisible();
  const link = new URL((await page.getByRole("link", { name: "Set up the app" }).getAttribute("href"))!);
  expect([link.protocol, link.host, link.searchParams.get("v")]).toEqual(["plexara:", "connect", "1"]);
  expect(link.searchParams.get("name")).toBe(env("DESKTOP_APP_NAME"));
  expect(link.searchParams.get("url")).toMatch(/^http:\/\/localhost:\d+$/);
  await expect(page.getByText(env("DESKTOP_APP_NAME"), { exact: true })).toBeVisible();
});

test("the setup page says that the app is turned off", async ({ page }) => {
  await page.goto("/portal/desktop");
  await expect(page.getByText(/is turned off for/)).toBeVisible();
  await expect(page.getByRole("link", { name: "Set up the app" })).toHaveCount(0);
});

test("the browser asks before the app is signed in", async ({ page, context }) => {
  const { state } = await begin(page);
  await expect(page.getByText(env("DESKTOP_APP_USER"))).toBeVisible();
  await expect(page.getByText("laptop-of-3720")).toBeVisible();
  const link = await yes(page);
  expect([link.protocol, link.host, link.searchParams.get("state")]).toEqual(["plexara:", "auth", state]);
  // The browser itself is not signed in to the portal by it.
  expect((await context.cookies()).filter((c) => c.name === SESSION)).toEqual([]);
  // The question is answered once.
  await page.reload();
  await expect(page.getByRole("heading", { name: "This sign-in is no longer valid" })).toBeVisible();
});

const toProjects = (page: Page) => page.getByRole("navigation").getByRole("button", { name: "Projects", exact: true }).first();

test("an ordinary browser asks for a sign-in", async ({ page }) => {
  await page.goto("/portal/");
  await page.getByRole("button", { name: SIGNED_OUT }).first().click();
  await signInAtIdP(page);
  await expect(page.getByRole("navigation").first()).toBeVisible();
  expect(await page.evaluate(() => "plexaraDesktop" in window)).toBe(false);
  await page.context().clearCookies({ name: SESSION });
  // What the page still loads may bring up the sign-in before the press does.
  await toProjects(page).click({ timeout: 5_000 }).catch(() => undefined);
  const ended = page.getByRole("dialog", { name: ENDED });
  await expect(ended).toBeVisible();
  // The sign-in happens in this page, as before the app was there.
  const login = page.waitForRequest((r) => new URL(r.url()).pathname === "/portal/auth/login");
  await ended.getByRole("button", { name: "Sign in" }).click();
  await login;
  await expect(ended).toHaveCount(0);
  await expect(page.getByRole("navigation").first()).toBeVisible();
});

test("the app renews the session", async ({ page, browser }) => {
  // The person's browser answers the question; `page` is the app's window. The
  // app's own requests carry its header and no origin, and share its cookies.
  const outside = await browser.newContext({ baseURL: env("DESKTOP_APP_BASE_URL") });
  const asked = await outside.newPage();
  const { verifier } = await begin(asked);
  const code = (await yes(asked)).searchParams.get("code");
  await outside.close();
  const post = async (route: string, data: object) => {
    const res = await page.request.post(`/portal/auth/desktop/${route}`, { data, headers: APP });
    return res.ok() ? ((await res.json()) as { credential: string }).credential : "";
  };
  let credential = await post("session", { code, verifier });
  expect(credential).not.toBe("");

  let renewals = 0;
  await page.exposeFunction("appRenews", async () => {
    credential = await post("renew", { credential });
    renewals++; // the new cookie is there
    return credential !== "";
  });
  await page.addInitScript(() => {
    const w = window as unknown as { appRenews: () => Promise<boolean>; plexaraDesktop: unknown };
    w.plexaraDesktop = { version: 1, renewSession: () => w.appRenews(), signIn: () => undefined, setUnread: () => undefined, notify: () => undefined, onOpen: () => undefined };
  });

  await page.goto("/portal/");
  await expect(page.getByRole("navigation").first()).toBeVisible();
  expect(renewals, "the cookie was good").toBe(0);

  await page.context().clearCookies({ name: SESSION });
  await toProjects(page).click();
  await expect(page.getByRole("heading", { name: "Projects", exact: true }).first()).toBeVisible();
  await expect.poll(() => renewals, { message: "the portal asked the app for a new session" }).toBeGreaterThan(0);
  await expect(page.getByRole("dialog", { name: ENDED })).toHaveCount(0);

  // The page opens again with the cookie gone from the start.
  await page.context().clearCookies({ name: SESSION });
  const before = renewals;
  await page.reload();
  await expect(page.getByRole("heading", { name: "Projects", exact: true }).first()).toBeVisible();
  await expect.poll(() => renewals).toBeGreaterThan(before);
  await expect(page.getByRole("dialog", { name: ENDED })).toHaveCount(0);

  // Signed out, the app has no new session to give.
  await page.request.post("/portal/auth/desktop/end", { data: { credential }, headers: APP });
  await page.context().clearCookies({ name: SESSION });
  await page.reload();
  await expect(page.getByRole("button", { name: /^Sign in/ }).first()).toBeVisible();
});
