import { test, expect, type Browser, type FrameLocator, type Page } from "@playwright/test";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

// #2069 and #2395: each case is one HTML asset test/acceptance saved, named in
// EMBED_CASES with its public share and what to check of its video.
const env = (name: string): string => {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance (issue_2069, issue_2395)`);
  return v;
};

type Case = {
  name: string;
  asset: string;
  publicShare?: string;
  /** A <video> in the document: whether it plays, and whether it seeks. */
  videos?: { selector: string; plays: boolean; seeks?: boolean }[];
  /** A player frame by host: whether the frame's policy lets it load. */
  frames?: { host: string; allowed: boolean }[];
  /** A YouTube or Vimeo card, and the address its button opens. */
  cards?: { video: string; opens: string }[];
};

const cases = (): Case[] => JSON.parse(env("EMBED_CASES")) as Case[];

/** Console messages reporting something a policy refused, which name the address. */
function watchRefusals(page: Page): string[] {
  const refusals: string[] = [];
  const refused = (text: string) => /Content Security Policy|Refused to (load|frame|connect)/i.test(text);
  page.on("console", (m) => {
    if (refused(m.text())) refusals.push(m.text());
  });
  return refusals;
}

async function signedIn(browser: Browser): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await page.goto("/portal/auth/login?return_to=" + encodeURIComponent("/portal/"));
  await page.locator("#username").fill(env("EMBED_SIGN_IN_EMAIL"));
  await page.locator("#password").fill(env("EMBED_SIGN_IN_PASSWORD"));
  await page.locator("#kc-login").click();
  await page.locator("nav").first().waitFor({ state: "visible", timeout: 30_000 });
  return page;
}

/** The asset's own frame: the srcdoc document the viewer draws an HTML asset in. */
function assetFrame(page: Page): FrameLocator {
  return page.frameLocator('iframe[title="HTML Preview"]');
}

async function checkVideo(page: Page, frame: FrameLocator, v: NonNullable<Case["videos"]>[number], refusals: string[]) {
  const video = frame.locator(v.selector);
  await expect(video, `${v.selector} is not in the document`).toHaveCount(1);
  if (!v.plays) {
    await expect
      .poll(async () => refusals.some((r) => /media/i.test(r)) || (await video.evaluate((el: HTMLVideoElement) => el.error !== null || el.networkState === 3)), {
        message: `${v.selector} was not refused`,
      })
      .toBe(true);
    expect(await video.evaluate((el: HTMLVideoElement) => el.readyState), `${v.selector} loaded`).toBe(0);
    return;
  }
  await video.evaluate((el: HTMLVideoElement) => {
    el.muted = true;
    return el.play();
  });
  await expect.poll(() => video.evaluate((el: HTMLVideoElement) => el.currentTime), { message: `${v.selector} does not play` }).toBeGreaterThan(0.5);
  if (v.seeks) {
    await video.evaluate(
      (el: HTMLVideoElement) =>
        new Promise<void>((resolve) => {
          el.pause();
          el.addEventListener("seeked", () => resolve(), { once: true });
          el.currentTime = 12;
        }),
    );
    expect(await video.evaluate((el: HTMLVideoElement) => Math.round(el.currentTime))).toBe(12);
    await expect.poll(() => video.evaluate((el: HTMLVideoElement) => el.readyState), { message: `${v.selector} did not load after seeking` }).toBeGreaterThanOrEqual(2);
  }
}

async function checkFrame(page: Page, f: NonNullable<Case["frames"]>[number], refusals: string[]) {
  if (f.allowed) {
    await expect
      .poll(() => page.frames().some((fr) => fr.url().includes(f.host)), { message: `the ${f.host} frame did not load` })
      .toBe(true);
    expect(refusals.filter((r) => r.includes(f.host)), `the ${f.host} frame was refused`).toEqual([]);
    return;
  }
  await expect.poll(() => refusals.some((r) => r.includes(f.host)), { message: `the ${f.host} frame was not refused` }).toBe(true);
}

/**
 * The provider pages a card opens. The criterion is that the click opens the
 * address, which the request proves; the page itself is never loaded. Loading
 * YouTube and Vimeo in tabs left open made every later step of the run wait
 * on two third-party players on a loaded runner, and the opener acts on a
 * card's message only while the click is a current user activation (#2748).
 */
const PROVIDER_PAGES = /^https:\/\/(www\.youtube\.com\/watch|vimeo\.com\/)/;

/**
 * Records, in the page around the asset's frame, each message a frame posts
 * with whether the reader's click was still a current activation when it
 * arrived, and each window.open with its result, so a card that opened
 * nothing says where it stopped (#2748).
 */
async function traceOpens(page: Page) {
  await page.addInitScript(() => {
    if (window.top !== window) return;
    const trail: unknown[] = [];
    (window as unknown as { __opens: unknown[] }).__opens = trail;
    addEventListener("message", (e) => {
      const d = e.data as { type?: unknown; video?: unknown } | null;
      trail.push({ at: Math.round(performance.now()), message: d?.type, video: d?.video, active: navigator.userActivation?.isActive });
    }, true);
    const open = window.open.bind(window);
    window.open = (...args: Parameters<typeof window.open>) => {
      const w = open(...args);
      trail.push({ at: Math.round(performance.now()), open: String(args[0]), opened: w !== null });
      return w;
    };
  });
}

/**
 * The criteria reach no host outside the dev stack (#2857). A video host's
 * player page, a CDN clip and a poster are answered here from fixture files,
 * at their real addresses, so the page's content policy is still judged on
 * those addresses: a host off the list is refused before any request, and a
 * listed one loads the fixture. Every other request to a host that is not the
 * stack's is refused and recorded, and the case fails naming it.
 */
const FIXTURES = path.join(path.dirname(fileURLToPath(import.meta.url)), "fixtures");
const FIXTURE_ROUTES: Array<[RegExp, string, string]> = [
  [/^https:\/\/fast\.wistia\.(net|com)\//, "player.html", "text/html"],
  [/^https:\/\/interactive-examples\.mdn\.mozilla\.net\/.*\.(mp4|webm)$/, "clip.webm", "video/webm"],
  [/^https:\/\/interactive-examples\.mdn\.mozilla\.net\/.*\.(jpg|png)$/, "poster.jpg", "image/jpeg"],
  [/^https:\/\/i\.ytimg\.com\//, "poster.jpg", "image/jpeg"],
  [/^https:\/\/i\.vimeocdn\.com\//, "poster.jpg", "image/jpeg"],
];
const escaped: string[] = [];

function local(url: string): boolean {
  const host = new URL(url).hostname;
  return host === "localhost" || host === "127.0.0.1" || url.startsWith("data:") || url.startsWith("blob:");
}

/** watched is a page whose provider pages are never loaded, whose outside
 * requests are answered from fixtures or refused, and whose opens are traced. */
async function watched(page: Page): Promise<Page> {
  await page.context().route(
    (url) => !local(url.toString()),
    async (route) => {
      const url = route.request().url();
      if (PROVIDER_PAGES.test(url)) return route.abort();
      for (const [pattern, file, contentType] of FIXTURE_ROUTES) {
        if (pattern.test(url)) {
          return route.fulfill({ body: fs.readFileSync(path.join(FIXTURES, file)), contentType, headers: { "access-control-allow-origin": "*" } });
        }
      }
      escaped.push(url);
      return route.abort();
    },
  );
  await traceOpens(page);
  return page;
}

/**
 * checkCard clicks a card and waits for the provider page it opens. The tab
 * that page opens in is closed and the asset's page brought back to the front
 * before the next card is clicked: headless Chrome puts the new tab in front,
 * and a click on the next card, made while the asset's page was behind it,
 * never reached the frame (#2824; the page saw no message for it).
 */
async function checkCard(page: Page, frame: FrameLocator, card: NonNullable<Case["cards"]>[number]) {
  const button = frame.locator(`[data-mcp-video="${card.video}"]`);
  await expect(button, `no card for ${card.video}`).toBeVisible();
  const context = page.context();
  const opened = context.waitForEvent("request", { predicate: (r) => r.url().startsWith(card.opens), timeout: 30_000 });
  const tab = context.waitForEvent("page", { timeout: 30_000 }).catch(() => null);
  const clicked = await page.evaluate(() => Math.round(performance.now()));
  await button.click();
  try {
    await opened;
  } catch (err) {
    const trail = await page.evaluate(() => (window as unknown as { __opens?: unknown[] }).__opens ?? []);
    const why = `${card.video} opened nothing; clicked at ${clicked}, the page saw ${JSON.stringify(trail)}`;
    throw new Error(`${why}: ${(err as Error).message}`, { cause: err });
  }
  const opener = await tab;
  if (opener && opener !== page) await opener.close();
  await page.bringToFront();
}

for (const c of cases()) {
  test(`criterion browser: ${c.name}`, async ({ browser }) => {
    const signed = await watched(await signedIn(browser));
    const anon = await watched(await (await browser.newContext()).newPage());
    const surfaces: Array<[string, Page, string]> = [["asset page", signed, `/portal/assets/${c.asset}`]];
    if (c.publicShare) surfaces.push(["public share, signed out", anon, c.publicShare]);
    const failures: string[] = [];
    for (const [surface, page, path] of surfaces) {
      const refusals = watchRefusals(page);
      await page.goto(path);
      const frame = assetFrame(page);
      try {
        await expect(page.locator('iframe[title="HTML Preview"]')).toHaveAttribute("allow", /fullscreen/);
        for (const v of c.videos ?? []) await checkVideo(page, frame, v, refusals);
        for (const f of c.frames ?? []) await checkFrame(page, f, refusals);
        for (const card of c.cards ?? []) await checkCard(page, frame, card);
      } catch (e) {
        failures.push(`${c.name} on the ${surface}: ${(e as Error).message}`);
      }
      page.removeAllListeners("console");
    }
    expect(failures, failures.join("\n")).toEqual([]);
    expect(escaped, `requests to hosts outside the dev stack: ${escaped.join(", ")}`).toEqual([]);
  });
}
