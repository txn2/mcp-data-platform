import { test, expect, type Browser, type Page } from "@playwright/test";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";
import { routes } from "./route-manifest";
import { measurePhoneFit, type PhoneFit } from "./helpers/phonefit";

/**
 * The portal at a phone's width (#2463). Every route of the screenshot route
 * manifest, each tab and each opened drawer or dialog the manifest captures,
 * is opened signed in as an administrator and as a non-admin, and fails when
 * the page scrolls sideways or a dialog is wider than the screen. Nothing
 * else in the suite opens a portal route narrower than a laptop, so a page
 * that broke on a phone passed every gate.
 *
 * PHONE_WIDTHS (default 375,768: a phone and a tablet beside the sidebar) and PHONE_ROLES (default admin,analyst) choose
 * the passes; PHONE_CAPTURE=1 writes each route's screenshot under
 * build/phone-width/<width>/<role>/ for review.
 */

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const OUT = path.resolve(__dirname, "..", "..", "..", "build", "phone-width");
const WIDTHS = (process.env["PHONE_WIDTHS"] ?? "375,768").split(",").map(Number);
const ROLES = (process.env["PHONE_ROLES"] ?? "admin,analyst").split(",") as Array<"admin" | "analyst">;
const CAPTURE = process.env["PHONE_CAPTURE"] === "1";

function contextOptions(width: number) {
  return {
    viewport: { width, height: 812 },
    deviceScaleFactor: CAPTURE ? 2 : 1,
    isMobile: true,
    hasTouch: true,
    reducedMotion: "reduce" as const,
    colorScheme: "light" as const,
  };
}

/** Signs a context in as role once and returns its storage, which each
 * route's own fresh context starts from: a route that leaves its page hung
 * cannot hold up the next. */
async function signedInState(browser: Browser, width: number, role: "admin" | "analyst") {
  const context = await browser.newContext(contextOptions(width));
  await context.addInitScript((r) => {
    try {
      localStorage.setItem("mock-persona", r);
      localStorage.setItem("mcp-portal-theme", "light");
    } catch {
      // storage unavailable
    }
  }, role);
  const page = await context.newPage();
  await signIn(page);
  const state = await context.storageState();
  await context.close();
  return state;
}

/** Signs in to the mock portal. At a phone's width the sidebar is not shown
 * and the header's menu button says the shell has loaded; from 768 pixels the
 * sidebar does. */
async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/");
  const shell = page.getByRole("button", { name: "Open navigation" }).or(page.locator("nav").first());
  const apiKey = page.locator('input[placeholder="API Key"], input[placeholder="X-API-Key"]').first();
  const which = await Promise.race([
    shell.waitFor({ state: "visible", timeout: 30_000 }).then(() => "shell" as const),
    apiKey.waitFor({ state: "visible", timeout: 30_000 }).then(() => "login" as const),
  ]);
  if (which === "login") {
    await apiKey.fill("mock-screenshot-key");
    await page.getByRole("button", { name: /sign in with api key/i }).click();
    await shell.waitFor({ state: "visible", timeout: 15_000 });
  }
}

/** Waits for the route to settle, bounded at every step so a page that polls
 * on an interval does not hold the pass. */
async function settle(page: Page, waitFor?: string): Promise<void> {
  await page.waitForLoadState("networkidle", { timeout: 2_500 }).catch(() => {});
  if (waitFor) await page.waitForSelector(waitFor, { timeout: 5_000 }).catch(() => {});
  const spinners = page
    .waitForFunction(() => document.querySelectorAll(".animate-spin, .animate-pulse").length === 0, {
      timeout: 2_000,
    })
    .catch(() => {});
  await Promise.race([spinners, page.waitForTimeout(1_500)]);
  await page.waitForTimeout(200);
}

function record(width: number, role: string, name: string, fit: PhoneFit, actionError: string | null) {
  const dir = path.join(OUT, String(width), role);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, `${name}.json`), JSON.stringify({ name, width, role, actionError, ...fit }, null, 2));
}

// The non-admin pass opens the routes a non-admin reaches; an admin route
// answers a non-admin with the same refusal page every time.
const routesFor = (role: "admin" | "analyst") =>
  routes.filter((r) => !r.desktopOnly && (role === "admin" || r.category === "user"));

for (const width of WIDTHS) {
  for (const role of ROLES) {
    test.describe(`${width}px ${role}`, () => {
      let state: Awaited<ReturnType<typeof signedInState>>;
      test.beforeAll(async ({ browser }) => {
        state = await signedInState(browser, width, role);
      });

      for (const route of routesFor(role)) {
        for (const tab of route.tabs ?? [undefined]) {
          const name = `${route.category}-${route.slug}${tab ? `-${tab}` : ""}`;
          test(name, async ({ browser }) => {
            const context = await browser.newContext({ ...contextOptions(width), storageState: state });
            try {
              await checkRoute(await context.newPage(), { width, role, name, route, tab });
            } finally {
              await context.close();
            }
          });
        }
      }
    });
  }
}

interface RouteCheck {
  width: number;
  role: string;
  name: string;
  route: (typeof routes)[number];
  tab: string | undefined;
}

async function checkRoute(page: Page, { width, role, name, route, tab }: RouteCheck): Promise<void> {
  const target = tab ? `${route.path}#${tab}` : route.path;
  await page.goto(target, { waitUntil: "domcontentloaded" });
  // The shell first: on a loaded runner the dev server compiles a route's
  // chunk while the page waits, and a page measured before its header drew
  // read as having no navigation (#2857's runner, 20 of 392). A shell that
  // never draws is still reported, by the navigation check below.
  //
  // The signed-in state a worker saved can outlive the portal's session on a
  // slow run: on #2857's acceptance runner the routes after the first hour
  // opened on "Your session has expired". A route that opens on the sign-in
  // form signs in again and opens once more; it is the session, not the page.
  const shell = page.getByRole("button", { name: "Open navigation" }).or(page.locator("nav").first()).first();
  const apiKey = page.locator('input[placeholder="API Key"], input[placeholder="X-API-Key"]').first();
  const which = await Promise.race([
    shell.waitFor({ state: "visible", timeout: 45_000 }).then(() => "shell" as const),
    apiKey.waitFor({ state: "visible", timeout: 45_000 }).then(() => "login" as const),
  ]).catch(() => "none" as const);
  if (which === "login") {
    await signIn(page);
    await page.goto(target, { waitUntil: "domcontentloaded" });
    await shell.waitFor({ state: "visible", timeout: 45_000 }).catch(() => {});
  }
  await settle(page, route.waitFor);
  // A capture's own step (opening a drawer, a tab, a dialog) runs as it does
  // for the desktop screenshot. A step that cannot run here is reported
  // beside the route: a control the step clicks that a phone does not show is
  // an action a phone cannot reach, or a desktop-only step (#2723's one-link
  // intro).
  let actionError: string | null = null;
  if (route.beforeCapture) {
    try {
      await route.beforeCapture(page);
      await page.waitForTimeout(300);
    } catch (err) {
      actionError = String(err instanceof Error ? err.message : err).split("\n")[0] ?? "error";
    }
  }
  let fit = await measurePhoneFit(page);
  // A page with no navigation is loaded once more before it is judged, and
  // what it showed is kept for the failure: on the CI acceptance runner a run
  // of routes read as having none while every one passed elsewhere (#2857).
  let shown = "";
  if (!fit.navigation) {
    shown = `${page.url()} showed: ${(await page.evaluate(() => document.body.innerText).catch(() => "")).replace(/\s+/g, " ").slice(0, 240)}`;
    await page.reload({ waitUntil: "domcontentloaded" }).catch(() => {});
    await page
      .getByRole("button", { name: "Open navigation" })
      .or(page.locator("nav").first())
      .first()
      .waitFor({ state: "visible", timeout: 45_000 })
      .catch(() => {});
    await settle(page, route.waitFor);
    fit = await measurePhoneFit(page);
  }
  record(width, role, name, fit, actionError);
  if (CAPTURE) {
    await page.screenshot({ path: path.join(OUT, String(width), role, `${name}.png`) });
  }
  expect(
    fit.pageOverflow,
    `${name} at ${width}px (${role}) scrolls sideways: ${JSON.stringify(fit.pageOverflow)}; widest content: ${JSON.stringify(fit.offenders.slice(0, 5))}`,
  ).toEqual([]);
  expect(
    fit.dialogsTooWide,
    `${name} at ${width}px (${role}) opens a dialog wider than the screen: ${JSON.stringify(fit.dialogsTooWide)}`,
  ).toEqual([]);
  expect(fit.navigation, `${name} at ${width}px (${role}) has no way to open the navigation; ${shown}`).toBe(true);
}
