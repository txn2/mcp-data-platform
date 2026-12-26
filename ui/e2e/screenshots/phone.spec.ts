import { test, expect, type Browser, type Page } from "@playwright/test";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";
import { routes } from "./route-manifest";
import AxeBuilder from "@axe-core/playwright";
import { notAllowed } from "./helpers/exceptions";
import { measurePhoneFit, type PhoneFit } from "./helpers/phonefit";
import { loadingEnded } from "./helpers/wait";

/**
 * The portal at a phone's width (#2463). Every route of the screenshot route
 * manifest, each tab and each opened drawer or dialog the manifest captures,
 * is opened signed in as an administrator and as a non-admin, and fails when
 * the page scrolls sideways or a dialog is wider than the screen. Nothing
 * else in the suite opens a portal route narrower than a laptop, so a page
 * that broke on a phone passed every gate.
 *
 * Each is then read again one size up, and by axe in both themes (#3268): a
 * page fails on something to press under 44 pixels, text under 12, a table on a
 * phone, contrast, a missing name or a wrong role, unless page-exceptions.json
 * lists it as a page that is not rebuilt yet. The portal's fonts are its own,
 * so a request for one from another host fails too.
 *
 * PHONE_WIDTHS (default 375,768: a phone, and a tablet beside the bar) and
 * PHONE_ROLES (default admin,analyst) choose the passes; PHONE_CAPTURE=1 writes
 * each route's screenshot under build/phone-width/<width>/<role>/ for review.
 */

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const OUT = path.resolve(__dirname, "..", "..", "..", "build", "phone-width");
const WIDTHS = (process.env["PHONE_WIDTHS"] ?? "375,768").split(",").map(Number);
const ROLES = (process.env["PHONE_ROLES"] ?? "admin,analyst").split(",") as Array<"admin" | "analyst">;
/** The size each pass is read at again: a wider phone, a small laptop. */
const NEXT_UP: Record<number, number> = { 375: 390, 768: 1024 };
/** Records what every page has without failing it, for the first version of page-exceptions.json. */
const SEED = process.env["PHONE_SEED"] === "1";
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

/** Signs in to the mock portal. The bar of sections, below the page on a phone
 * and beside it from 768 pixels, says the shell has loaded. */
async function signIn(page: Page): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const shell = page.locator("nav").first();
  const apiKey = page.getByLabel("Access key", { exact: true });
  const which = await Promise.race([
    shell.waitFor({ state: "visible", timeout: 30_000 }).then(() => "shell" as const),
    apiKey.waitFor({ state: "visible", timeout: 30_000 }).then(() => "login" as const),
  ]);
  if (which === "login") {
    await apiKey.fill("mock-screenshot-key");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await shell.waitFor({ state: "visible", timeout: 15_000 });
  }
}

/** Waits for the route to settle, bounded at every step so a page that polls
 * on an interval does not hold the pass. */
async function settle(page: Page, waitFor?: string): Promise<void> {
  await page.waitForLoadState("networkidle", { timeout: 10_000 }).catch(() => {});
  if (waitFor) await page.waitForSelector(waitFor, { timeout: 10_000 }).catch(() => {});
  await loadingEnded(page);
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

const signedIn = new Map<string, ReturnType<typeof signedInState>>();

/** Signs in once for each worker. Not a beforeAll, which would keep a whole width and role in one part of a run split with --shard. */
function signedInOnce(browser: Browser, width: number, role: "admin" | "analyst") {
  const as = `${width} ${role}`;
  const state = signedIn.get(as) ?? signedInState(browser, width, role);
  signedIn.set(as, state);
  return state;
}

for (const width of WIDTHS) {
  for (const role of ROLES) {
    test.describe(`${width}px ${role}`, () => {
      for (const route of routesFor(role)) {
        for (const tab of route.tabs ?? [undefined]) {
          const name = `${route.category}-${route.slug}${tab ? `-${tab}` : ""}`;
          test(name, async ({ browser }) => {
            const context = await browser.newContext({ ...contextOptions(width), storageState: await signedInOnce(browser, width, role) });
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

/** What axe finds, in both themes. The page is not opened again for the dark one. */
type NodeResult = Awaited<ReturnType<AxeBuilder["analyze"]>>["violations"][number]["nodes"][number];

/** What a bar that stays in view covers now is uncovered by scrolling, so it is not too small to press. */
async function covered(page: Page, node: NodeResult): Promise<boolean> {
  const by = node.any.flatMap((a) => a.relatedNodes ?? []).map((r) => r.target.join(" "));
  return page.evaluate(([target, others]) => {
    const bar = (el: Element | null): Element | null => (!el || getComputedStyle(el).position === "sticky" ? el : bar(el.parentElement));
    const own = document.querySelector(target);
    return others.some((o) => { const over = bar(document.querySelector(o)); return over !== null && !over.contains(own); });
  }, [node.target.join(" "), by] as const);
}

async function axe(page: Page): Promise<Record<string, string[]>> {
  const found: Record<string, string[]> = {};
  // Colors fade from one theme to the other, and are read once they are there.
  await page.addStyleTag({ content: "*, *::before, *::after { transition: none !important; }" });
  // An open menu keeps the cursor inside and hides the page behind it from
  // screen readers: nothing there can be reached.
  const menu = (await page.locator("[role=menu]:visible").count()) > 0;
  for (const dark of [false, true]) {
    await page.evaluate((d) => document.documentElement.classList.toggle("dark", d), dark);
    // Documents people made are framed, and have looks of their own.
    const read = new AxeBuilder({ page }).exclude("iframe");
    // Only contrast can differ in the dark theme: names and roles were read.
    const { violations } = await (dark ? read.withRules("color-contrast") : read.withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])).analyze();
    for (const v of violations.filter((v) => !(menu && v.id === "aria-hidden-focus"))) {
      const nodes: NodeResult[] = [];
      for (const n of v.nodes) if (v.id !== "target-size" || !(await covered(page, n))) nodes.push(n);
      if (nodes.length > 0) found[`axe:${v.id}`] ??= nodes.slice(0, 4).map((n) => `${n.target.join(" ")}${dark ? " (dark)" : ""}`);
    }
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  return found;
}

const fromElsewhere = (page: Page) => {
  const fonts: string[] = [];
  page.on("request", (r) => {
    // A document a person made may ask for its own fonts, in its own frame.
    if (r.resourceType() === "font" && r.frame() === page.mainFrame() && new URL(r.url()).host !== new URL(page.url()).host) fonts.push(r.url());
  });
  return fonts;
};

/** Opens a page, signing in again when the session is over. */
async function openRoute(page: Page, target: string): Promise<void> {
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
  const shell = page.locator("nav").first();
  const signInPage = page.getByText("Sign in with an access key").or(page.getByLabel("Access key", { exact: true })).first();
  const which = await Promise.race([
    shell.waitFor({ state: "visible", timeout: 45_000 }).then(() => "shell" as const),
    signInPage.waitFor({ state: "visible", timeout: 45_000 }).then(() => "login" as const),
  ]).catch(() => "none" as const);
  if (which === "login") {
    await signIn(page);
    await page.goto(target, { waitUntil: "domcontentloaded" });
    await shell.waitFor({ state: "visible", timeout: 45_000 }).catch(() => {});
  }
}

/** Runs a capture's own step, and returns why it could not run. */
async function ownStep(page: Page, route: RouteCheck["route"]): Promise<string | null> {
  // A capture's own step (opening a drawer, a tab, a dialog) runs as it does
  // for the desktop screenshot. A step that cannot run here is reported
  // beside the route: a control the step clicks that a phone does not show is
  // an action a phone cannot reach, or a desktop-only step (#2723's one-link
  // intro).
  try {
    await route.beforeCapture?.(page);
    if (!route.beforeCapture) return null;
    await loadingEnded(page);
    await page.waitForTimeout(300);
    return null;
  } catch (err) {
    return String(err instanceof Error ? err.message : err).split("\n")[0] ?? "error";
  }
}

/** Reads the page, once more when it showed no navigation. */
async function withNavigation(page: Page, route: RouteCheck["route"]): Promise<{ fit: PhoneFit; shown: string }> {
  let fit = await measurePhoneFit(page);
  // A page with no navigation is loaded once more before it is judged, and
  // what it showed is kept for the failure: on the CI acceptance runner a run
  // of routes read as having none while every one passed elsewhere (#2857).
  let shown = "";
  if (!fit.navigation) {
    shown = `${page.url()} showed: ${(await page.evaluate(() => document.body.innerText).catch(() => "")).replace(/\s+/g, " ").slice(0, 240)}`;
    await page.reload({ waitUntil: "domcontentloaded" }).catch(() => {});
    await page
      .locator("nav")
      .first()
      .waitFor({ state: "visible", timeout: 45_000 })
      .catch(() => {});
    await settle(page, route.waitFor);
    fit = await measurePhoneFit(page);
  }
  return { fit, shown };
}

/** Reads the page one size up, and adds what it has there to what was found. */
async function nextUp(page: Page, width: number, found: Record<string, string[]>): Promise<PhoneFit | null> {
  const next = NEXT_UP[width];
  if (!next) return null;
  await page.setViewportSize({ width: next, height: 812 });
  // A chart takes the new width some frames after the page does, later still on
  // a busy machine: a page that is too wide is looked at again before it counts.
  let wider: PhoneFit;
  const until = Date.now() + 10_000;
  do {
    await page.waitForTimeout(150);
    wider = await measurePhoneFit(page);
  } while (wider.pageOverflow.length > 0 && Date.now() < until);
  for (const [look, what] of Object.entries(wider.found)) found[look] = [...(found[look] ?? []), ...what.map((w) => `${w} at ${next}px`)];
  return wider;
}

async function checkRoute(page: Page, { width, role, name, route, tab }: RouteCheck): Promise<void> {
  const fonts = fromElsewhere(page);
  const target = tab ? `${route.path}#${tab}` : route.path;
  await openRoute(page, target);
  await settle(page, route.waitFor);
  const actionError = await ownStep(page, route);
  const { fit, shown } = await withNavigation(page, route);
  if (CAPTURE) {
    await page.screenshot({ path: path.join(OUT, String(width), role, `${name}.png`) });
  }
  const found: Record<string, string[]> = { ...fit.found, ...(role === "admin" ? await axe(page) : {}) };
  const wider = await nextUp(page, width, found);
  record(width, role, name, { ...fit, found }, actionError);
  expect(
    fit.pageOverflow,
    `${name} at ${width}px (${role}) scrolls sideways: ${JSON.stringify(fit.pageOverflow)}; widest content: ${JSON.stringify(fit.offenders.slice(0, 5))}`,
  ).toEqual([]);
  expect(
    fit.dialogsTooWide,
    `${name} at ${width}px (${role}) opens a dialog wider than the screen: ${JSON.stringify(fit.dialogsTooWide)}`,
  ).toEqual([]);
  expect(fit.navigation, `${name} at ${width}px (${role}) has no way to open the navigation; ${shown}`).toBe(true);
  if (!SEED) expect(notAllowed(name, found), `${name} at ${width}px (${role}) has what a page of the new look has not`).toEqual([]);
  expect(fonts, `${name} asks another host for a font`).toEqual([]);
  // A row of tabs hides what does not fit, so in a full page it could be pressed flat with its tabs still in it.
  const flat = await page.evaluate(() => [...document.querySelectorAll<HTMLElement>('[role="tablist"]')]
    .filter((row) => row.offsetParent && row.clientHeight < (row.querySelector<HTMLElement>('[role="tab"]')?.offsetHeight ?? 0) - 2)
    .map((row) => `${row.getAttribute("aria-label")}: ${row.clientHeight} px high`));
  expect(flat, `${name} at ${width}px (${role}) shows a row of tabs that cannot be read`).toEqual([]);
  // An administrator may do every step, and a tablet shows every control: a step that fails there names a control that is gone.
  if (role === "admin" && width >= 768) expect(actionError, `${name}: its step in the route manifest cannot be done`).toBeNull();

  expect(wider?.pageOverflow ?? [], `${name} at ${NEXT_UP[width]}px (${role}) scrolls sideways: ${JSON.stringify(wider?.offenders.slice(0, 5))}`).toEqual([]);
}
