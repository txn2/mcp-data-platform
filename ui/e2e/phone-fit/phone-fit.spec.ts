import { test, expect, type Browser, type Page } from "@playwright/test";
import { followRequests } from "../idle";

// #2463: each case is one worked example from a built-in visual page, saved
// as an asset by test/acceptance/issue_2463_test.go and named in
// PHONEFIT_CASES. A case fits when, 375 pixels wide, neither the portal's page
// area nor any document framed in it is wider than its own box.
const env = (name: string): string => {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_2463_test.go`);
  return v;
};

type Case = { name: string; asset: string };

const cases = (): Case[] => JSON.parse(env("PHONEFIT_CASES")) as Case[];

/** Signs in through the identity provider at a phone's width, where the
 * bar of sections at the bottom says the shell has loaded. */
async function signedIn(browser: Browser): Promise<Page> {
  const context = await browser.newContext({ viewport: { width: 375, height: 812 }, isMobile: true, hasTouch: true });
  const page = await context.newPage();
  await page.goto("/portal/auth/login?return_to=" + encodeURIComponent("/portal/"));
  await page.locator("#username").fill(env("PHONEFIT_SIGN_IN_EMAIL"));
  await page.locator("#password").fill(env("PHONEFIT_SIGN_IN_PASSWORD"));
  await page.locator("#kc-login").click();
  await page.getByRole("navigation", { name: "Sections" }).waitFor({ state: "visible", timeout: 30_000 });
  return page;
}

/** What scrolls sideways: the portal's own scroll containers and each framed
 * document, with their widths. */
async function overflow(page: Page): Promise<string[]> {
  const found: string[] = [];
  const shell = await page.evaluate(() =>
    [document.documentElement, document.body, ...Array.from(document.querySelectorAll("main"))]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.tagName.toLowerCase()} ${el.scrollWidth}>${el.clientWidth}`),
  );
  found.push(...shell.map((s) => `portal ${s}`));
  for (const frame of page.frames()) {
    if (frame === page.mainFrame()) continue;
    try {
      const inner = await frame.evaluate(() => {
        const el = document.scrollingElement ?? document.documentElement;
        const wide = Array.from(document.body?.querySelectorAll("*") ?? [])
          .filter((n) => n.getBoundingClientRect().right > el.clientWidth + 1)
          .slice(0, 3)
          .map((n) => `${n.tagName.toLowerCase()}${n.id ? "#" + n.id : ""} right=${Math.round(n.getBoundingClientRect().right)}`);
        return el.scrollWidth > el.clientWidth + 1 ? `${el.scrollWidth}>${el.clientWidth} widest: ${wide.join(", ")}` : "";
      });
      if (inner) found.push(`document ${frame.url() || "(srcdoc)"} ${inner}`);
    } catch {
      // a frame navigating away
    }
  }
  return found;
}

test("criterion phone: every worked example fits a 375-pixel screen on its asset page", async ({ browser }) => {
  const page = await signedIn(browser);
  const failures: string[] = [];
  const requestsEnded = followRequests(page);
  for (const c of cases()) {
    await page.goto(`/portal/assets/${c.asset}`);
    await requestsEnded(15_000).catch(() => {});
    // The document's own scripts lay it out after load.
    await page.waitForTimeout(3_000);
    const wide = await overflow(page);
    if (wide.length) failures.push(`${c.name}: ${wide.join("; ")}`);
  }
  expect(failures, failures.join("\n")).toEqual([]);
});
