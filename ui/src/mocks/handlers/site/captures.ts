import { http, HttpResponse } from "msw";

import type { AccessibilityProblem, Capture, CaptureAsk, CaptureFound, PagePlace, Places, ScreenSize } from "@/api/sites/captures";
import { isPage, addressOfPage } from "../../data/siteFilesOf";
import { ago, envOf, nextId, releaseOf, type MockSite } from "../../data/siteStore";
import { problem } from "../answers";
import { done, forSite, search, SITES_BASE } from "./about";
import { startJob } from "./jobs";

// Pictures of pages (#3385). They are kept in the browser of the mock, by site.

const SCREEN: Record<ScreenSize, [number, number]> = { phone: [390, 844], tablet: [820, 1180], desktop: [1280, 800] };
const captures = new Map<string, Capture[]>();
const removed = new Map<string, Capture>();

const place = (kind: PagePlace["kind"], name: string, selector: string, x: number, y: number, width: number, height: number): PagePlace => ({ kind, name, selector, x, y, width, height });
const placesOn = (w: number): PagePlace[] => [
  place("button", "Menu", "#open-menu", w - 60, 8, 44, 40), place("heading", "Find a store near you", "h1", 16, 84, Math.min(w - 32, 320), 38), place("field", "City or street", "#search", 16, 144, Math.min(w - 32, 520), 46), place("button", "Search", "#search-go", 16, 202, 160, 46),
  place("picture", "Map", ".map", 16, 266, w - 32, 220), ...["Harbor Street", "Old Mill", "Station Square"].map((n, i) => place("link", n, `.store:nth-child(${i + 1}) a`, 16, 510 + i * 90, w - 32, 76)),
];

const PROBLEMS: AccessibilityProblem[] = [
  { impact: "critical", rule: "label", help: "Form elements must have labels", elements: 1, selectors: ["#search"] }, { impact: "serious", rule: "color-contrast", help: "Text must have enough contrast with its background", elements: 3, selectors: [".store:nth-child(1) a", ".store:nth-child(2) a", ".store:nth-child(3) a"] },
  { impact: "serious", rule: "image-alt", help: "Images must have alternate text", elements: 1, selectors: [".map"] }, { impact: "moderate", rule: "heading-order", help: "Heading levels should only increase by one", elements: 1, selectors: ["h1"] },
];

const screensOf = (a: CaptureAsk): [string, number, number][] => (a.width ? [[String(a.width), a.width, a.height ?? 800]] : (a.sizes ?? [a.size ?? "desktop"]).map((s) => [s, ...SCREEN[s]]));

function partOf(a: CaptureAsk, w: number, h: number) {
  const element = a.clip_selector && placesOn(w).find((p) => p.selector === a.clip_selector);
  if (element) return { x: element.x, y: element.y, width: element.width, height: element.height };
  return a.clip ?? { x: 0, y: 0, width: w, height: a.full_page ? 1500 : h };
}

function foundOn(a: CaptureAsk, w: number) {
  const elements = placesOn(w);
  const places: Places = { elements, total: elements.length, marked: Object.fromEntries(elements.map((p) => [p.selector, p])) };
  const accessibility = a.accessibility ? { problems: PROBLEMS, total: 6, by_impact: { critical: 1, serious: 4, moderate: 1 } } : undefined;
  return { places, accessibility, page_width: w, page_height: 1500, wider_than_screen: false };
}

function draw(s: MockSite, env: string, a: CaptureAsk, at = new Date().toISOString()): Capture {
  const release = envOf(s, env)!.release;
  const pages = Object.keys(releaseOf(s, release)?.files ?? {}).filter(isPage).map(addressOfPage);
  const missing = !pages.includes(a.path.split(/[?#]/)[0]!);
  const screens = screensOf(a);
  const found: CaptureFound = {
    ...foundOn(a, screens[0]![1]), status: missing ? 404 : 200, not_found: missing, settled: true, notes: [], drawn_at: `https://${s.name}${a.path}`, writes: a.allow_writes ? [{ method: "POST", endpoint: "/endpoints/contact-us", status: 200 }] : [],
    failed: a.path === "/stores/" ? [{ url: "/img/map-tiles.png", status: 404 }] : [], loaded: a.loaded ? { files: [a.path, "/css/site.css", "/img/hero.png"].map((url) => ({ url, status: 200 })), total: 3 } : undefined, pictures: a.sizes ? screens.map(([size, w]) => ({ size, ...foundOn(a, w) })) : undefined,
  };
  return {
    id: nextId("shot"), environment: env, release, path: a.path, created_at: at, until: ago(-7 * 24 * 60), asked: { ...a, steps: a.steps?.map((x) => ("fill" in x ? { fill: x.fill } : x)) }, found,
    pictures: screens.map(([size, w, h]) => { const shows = partOf(a, w, h); return { size, y: shows.y, shows, width: shows.width, height: shows.height, content_type: a.format === "jpeg" ? "image/jpeg" : "image/png", bytes: 81_200 }; }),
  };
}

const of = (s: MockSite) => {
  if (!captures.has(s.name)) captures.set(s.name, s.environments[0]!.release > 1 ? [draw(s, "dev", { path: "/", sizes: ["phone", "tablet", "desktop"], accessibility: true }, ago(1500)), draw(s, "dev", { path: "/opening-hours", size: "phone" }, ago(1530)), draw(s, "dev", { path: "/contact", size: "phone", color_scheme: "dark" }, ago(4500))] : []);
  return captures.get(s.name)!;
};

/** The page as a drawing, with every place where the elements say it is. */
function picture(c: Capture, n: number): string {
  const p = c.pictures[n - 1]!;
  const { x, y, width, height } = p.shows;
  const w = SCREEN[p.size as ScreenSize]?.[0] ?? Number(p.size);
  const [bg, fg, soft] = c.asked.color_scheme === "dark" ? ["#14191f", "#e8edf2", "#26303a"] : ["#ffffff", "#1c2430", "#e6edf1"];
  const parts = placesOn(w).map((e) => `<rect x="${e.x}" y="${e.y}" width="${e.width}" height="${e.height}" rx="4" fill="${e.kind === "button" ? "#0e7490" : soft}"/><text x="${e.x + 8}" y="${e.y + 26}" font-size="16" font-family="sans-serif" fill="${e.kind === "button" ? "#fff" : fg}">${e.name}</text>`).join("");
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${x} ${y} ${width} ${height}" width="${width}" height="${height}"><rect x="${x}" y="${y}" width="${width}" height="${height}" fill="${bg}"/>${parts}</svg>`;
}

const one = (s: MockSite, id: unknown) => of(s).find((c) => c.id === id);
/** Pictures made before 1.200 are answered without the part of the page they show. */
const sent = (c: Capture) => (c.path === "/contact" ? { ...c, pictures: c.pictures.map(({ shows: _shows, ...p }) => p) } : c);
const signIn = (s: MockSite, env: string) => s.applications.some((a) => a.environments.includes(env));

export const siteCaptureHandlers = [
  http.get(`${SITES_BASE}/:site/environments/:name/page-elements`, forSite("open", (_s, request) => {
    const size = (search(request).get("size") ?? "desktop") as ScreenSize;
    const elements = placesOn(Number(search(request).get("width") ?? 0) || SCREEN[size][0]);
    return HttpResponse.json({ elements, total: elements.length });
  })),
  http.post(`${SITES_BASE}/:site/environments/:name/captures`, forSite("open", async (s, request, { name }) => {
    const a = (await request.json()) as CaptureAsk;
    const bad = (a.steps ?? []).findIndex((x) => Object.values(x)[0] === "#missing");
    return startJob(s, "capture", {
      environment: name!, steps: 2, step: 0,
      apply: () => {
        if (bad >= 0) return { status: "failed", error: `Step ${bad + 1} could not be done. There is no element “#missing” on the page.` };
        const c = draw(s, name!, a);
        captures.set(s.name, [c, ...of(s)]);
        return { result: { shot: c.id } };
      },
    });
  })),
  http.get(`${SITES_BASE}/:site/captures`, forSite("open", (s) => HttpResponse.json({ items: of(s).map(sent).map(({ found: _found, ...c }) => c), days: 7 }))),
  http.get(`${SITES_BASE}/:site/captures/:id`, forSite("open", (s, _r, { id }) => {
    const c = one(s, id);
    return c ? HttpResponse.json(sent(c)) : problem(404, "there is no such picture");
  })),
  http.get(`${SITES_BASE}/:site/captures/:id/pictures/:n`, forSite("open", (s, _r, { id, n }) => {
    const c = one(s, id);
    return c ? new HttpResponse(picture(c, Number(n)), { headers: { "Content-Type": "image/svg+xml" } }) : problem(404, "there is no such picture");
  })),
  http.get(`${SITES_BASE}/:site/captures/:id/download`, forSite("open", () => new HttpResponse("PK", { headers: { "Content-Type": "application/zip" } }))),
  http.delete(`${SITES_BASE}/:site/captures/:id`, forSite("open", (s, _r, { id }) => {
    const c = one(s, id);
    if (!c) return problem(404, "there is no such picture");
    removed.set(c.id, c);
    captures.set(s.name, of(s).filter((x) => x !== c));
    return done();
  })),
  http.post(`${SITES_BASE}/:site/captures/:id/restore`, forSite("open", (s, _r, { id }) => {
    const c = removed.get(id!);
    if (c) captures.set(s.name, [...of(s), c].sort((a, b) => b.created_at.localeCompare(a.created_at)));
    return done();
  })),
  http.get(`${SITES_BASE}/:site/environments/:name/capture-account`, forSite("open", (s, _r, { name }) => HttpResponse.json({ needed: signIn(s, name!), confirmed: false, signed_in: false, email: "", name: "", issuer: "", address: signIn(s, name!) ? `https://${s.name}.example.com/sign-in` : "" }))),
  http.delete(`${SITES_BASE}/:site/environments/:name/capture-account`, forSite("open", () => done())),
];
