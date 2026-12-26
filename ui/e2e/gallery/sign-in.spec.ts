import { expect, test, type BrowserContext, type Page } from "@playwright/test";

const KEY = "acme-key-7f31c2";
const USER = { user_id: "u1", email: "sam@example.com", roles: [], is_admin: false, csrf_token: "t1" };

interface Server {
  me: (key: string | undefined) => { status: number; body?: unknown };
  branding?: object;
  search?: number;
}

/** The app itself, with a server that answers as the test says. */
async function served(context: BrowserContext, server: Server): Promise<Page> {
  const page = await context.newPage();
  await page.route((url) => url.pathname.startsWith("/api/"), async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/v1/portal/me") {
      const { status, body = {} } = server.me(route.request().headers()["x-api-key"]);
      if (status === 0) return route.abort();
      return route.fulfill({ status, json: body });
    }
    if (url.pathname.endsWith("/public/branding")) return route.fulfill({ json: { portal_title: "Acme Data", ...server.branding } });
    if (url.pathname.endsWith("/portal/search") && server.search) return route.fulfill({ status: server.search, json: {} });
    return route.fulfill({ status: 404, json: { detail: "not served" } });
  });
  return page;
}

test.describe("the page itself", () => {
  test.use({ serviceWorkers: "block" });

  test("a typed key reaches the request and nothing else", async ({ context }) => {
    const keys: (string | undefined)[] = [];
    const page = await served(context, { me: (key) => { keys.push(key); return { status: 401 }; }, branding: { oidc_enabled: false } });
    const said: string[] = [];
    const asked: string[] = [];
    page.on("console", (m) => said.push(m.text()));
    page.on("request", (r) => asked.push(r.url() + (r.postData() ?? "")));
    await page.goto("/portal/");
    const field = page.getByLabel("Access key", { exact: true });
    await expect(field).toBeFocused();
    await page.keyboard.type(KEY);
    await page.keyboard.press("Enter");
    await expect(page.getByText("This key is not valid.").first()).toBeVisible();
    expect(keys).toContain(KEY);
    await expect(field).toHaveValue(KEY);

    const kept = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie, history.state, location.href]));
    expect(kept).not.toContain(KEY);
    expect(said.join("\n")).not.toContain(KEY);
    expect(asked.join("\n")).not.toContain(KEY);
    // The text of the page never shows it either, only the field holds it.
    expect(await page.locator("body").innerText()).not.toContain(KEY);
  });

  test("Show reveals the key, and Hide covers it again", async ({ context }) => {
    const page = await served(context, { me: () => ({ status: 401 }) });
    await page.goto("/portal/");
    const field = page.getByLabel("Access key", { exact: true });
    const cover = () => field.evaluate((e) => getComputedStyle(e).getPropertyValue("-webkit-text-security"));
    await field.fill(KEY);
    expect(await cover()).toBe("disc");
    await page.getByRole("button", { name: "Show the key" }).click();
    expect(await cover()).toBe("none");
    await page.getByRole("button", { name: "Hide the key" }).click();
    expect(await cover()).toBe("disc");
  });

  test("says that the portal is down instead of asking for a sign-in, and goes on when it is back", async ({ context }) => {
    let status = 503;
    const page = await served(context, { me: () => ({ status }), branding: { oidc_enabled: true, login_redirect: false } });
    await page.goto("/portal/");
    await expect(page.getByRole("heading", { name: "Acme Data is currently unavailable" })).toBeVisible();
    await expect(page.getByRole("button", { name: /^Sign in/ })).toHaveCount(0);
    await page.getByRole("button", { name: "Try again" }).click();
    await expect(page.getByText("Still unavailable. Try again in a few minutes.")).toBeVisible();
    status = 401;
    await page.getByRole("button", { name: "Try again" }).click();
    await expect(page.getByRole("button", { name: "Sign in with your work account" })).toBeVisible();
  });

  test("a sign-in that ends meanwhile is asked for over the page, and what was typed stays", async ({ context }) => {
    let me: { status: number; body?: unknown } = { status: 200, body: USER };
    const page = await served(context, { me: () => me, search: 401 });
    await page.goto("/portal/nonesuch");
    const field = page.getByRole("searchbox", { name: "Search" });
    await field.fill("weekly sales");
    const question = page.getByRole("dialog", { name: "Your session has expired" });
    await expect(question).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(question).toBeVisible();

    me = { status: 401 };
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await expect(question).toBeVisible();
    await expect(page.locator("input[type=search]").last()).toHaveValue("weekly sales");
  });
});

test.describe("in the gallery", () => {
  test.beforeEach(async ({ page }) => {
    await page.goto("/portal/gallery/sign-in");
    await page.getByRole("heading", { name: "The sign-in page" }).waitFor();
  });
  const shown = (page: Page, name: string) => page.locator(`section[data-specimen="${name}"]`);

  test("the key is one line away, by keyboard, and a refused one stays to be looked at", async ({ page }) => {
    const card = shown(page, "With an account, or a key");
    await expect(card.getByLabel("Access key", { exact: true })).toBeHidden();
    await card.getByText("Sign in with an access key").focus();
    await page.keyboard.press("Enter");
    const field = card.getByLabel("Access key", { exact: true });
    await expect(field).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(card.getByText("Enter an access key.").first()).toBeVisible();
    await field.fill("bad-key");
    await page.keyboard.press("Enter");
    await expect(card.getByText(/This key is not valid/).first()).toBeVisible();
    await expect(field).toHaveValue("bad-key");
    await expect(field).toBeFocused();
  });

  test("the question over an open page is answered only by signing in", async ({ page }) => {
    await shown(page, "Signed out while a page is open").getByRole("button", { name: "Sign out with something typed" }).click();
    const question = page.getByRole("dialog", { name: "Your session has expired" });
    await expect(question).toContainText("Your changes are kept while this page stays open.");
    await page.mouse.click(5, 5);
    await expect(question).toBeVisible();
    await expect(question.getByRole("button")).toHaveCount(1);
    await question.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(question).toBeHidden();
  });
});
