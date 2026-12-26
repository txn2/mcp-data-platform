import { http, HttpResponse } from "msw";

import type { AddressCheck, CheckedAddress, SitePageRow } from "@/api/sites/addresses";
import { addressOfPage, isPage, redirectsOf, titleOf, withRedirects, type MockFile } from "../../data/siteFilesOf";
import { ago, envOf, publish, releaseOf, remember, type MockEnvironment, type MockSite } from "../../data/siteStore";
import { mockUndo } from "../shared";
import { changedSince, forSite, search, SITES_BASE } from "./about";
import { startJob } from "./jobs";

// What an environment answers for an address, and the pages it has (#3386).

const LISTS: Record<string, string> = {
  txt_1: ["/", "/opening-hours.php", "/contact.php", "/news/2024-05", "/old-shop", "/files/price-list.pdf", "/jobs/apply", "/about-us/history", "/contact.php"].join("\n"),
  txt_2: `<?xml version="1.0"?><urlset>${Array.from({ length: 148 }, (_, i) => `<url><loc>https://www.example.org/${i < 4 ? ["", "contact", "about", "prices"][i] : `?p=${i}`}</loc></url>`).join("")}</urlset>`,
};
const TEXTS = [["txt_1", "old-addresses.txt", 3_100, "text"], ["txt_2", "sitemap.xml", 14_200, "text"]] as const;

const linesOf = (text: string) => (/<loc>/i.test(text) ? [...text.matchAll(/<loc>\s*([^<]+?)\s*<\/loc>/gi)].map((m) => m[1]!) : text.split(/\r?\n/).map((l) => l.trim()).filter((l) => l && !l.startsWith("#")));
const pathOf = (address: string) => (/^https?:\/\//i.test(address) ? address.replace(/^https?:\/\/[^/?#]+/i, "") || "/" : address).split(/[?#]/)[0]!;

export const pagesOf = (files: Record<string, MockFile>): SitePageRow[] => Object.keys(files).filter(isPage).map((path) => ({ path, address: addressOfPage(path), title: titleOf(files[path]) }));

/** A page with a similar name: the same without the ending of an old website. */
function similarTo(path: string, pages: SitePageRow[]): string | undefined {
  const bare = path.toLowerCase().replace(/\/index\.\w+$/, "/").replace(/\.\w+$/, "").replace(/[_\s]/g, "-");
  return pages.find((p) => p.address === bare || p.address === `/${bare.split("/")[1]}`)?.address;
}

function check(s: MockSite, e: MockEnvironment, address: string): CheckedAddress {
  if (!address.startsWith("/") && !/^https?:\/\/[^/?#\s]+/i.test(address)) return { address, result: "invalid" };
  const path = pathOf(address) || "/";
  const files = releaseOf(s, e.release)?.files ?? {};
  const pages = pagesOf(files);
  if (pages.some((p) => p.address === path)) return { address, result: "page", status: 200, content_type: "text/html; charset=utf-8" };
  const redirect = redirectsOf(files).find((r) => r.from === path);
  if (redirect) return { address, result: "redirect", status: redirect.status, target: redirect.to };
  const file = files[path.slice(1)];
  if (file) return { address, result: "file", status: 200, content_type: file.type };
  if (path.startsWith("/photos/")) return { address, result: "unreadable", folder: "photos of stores" };
  return { address, result: "not_found", status: 404, similar: similarTo(path, pages) };
}

export const siteAddressHandlers = [
  http.get(`${SITES_BASE}/:site/pages`, forSite("open", (s, request) => {
    const q = (search(request).get("q") ?? "").toLowerCase();
    const files = releaseOf(s, envOf(s, search(request).get("environment") || "dev")?.release ?? 0)?.files ?? {};
    const found = pagesOf(files).filter((p) => `${p.address} ${p.title}`.toLowerCase().includes(q)).sort((a, b) => Number(b.address.slice(1).startsWith(q)) - Number(a.address.slice(1).startsWith(q)) || a.address.localeCompare(b.address));
    return HttpResponse.json({ pages: found.slice(0, 50), total: found.length });
  })),
  http.post(`${SITES_BASE}/:site/environments/:name/addresses/check`, forSite("open", async (s, request, { name }) => {
    const { text } = (await request.json()) as { text: string };
    const e = envOf(s, name)!;
    const lines = linesOf(text);
    const once = [...new Set(lines)];
    const result = (): AddressCheck => {
      const items = once.map((a) => check(s, e, a));
      const counts = items.reduce<AddressCheck["counts"]>((n, a) => ({ ...n, [a.result]: (n[a.result] ?? 0) + 1 }), {});
      return { items, counts, release: e.release, environment: e.name, repeated: lines.length - once.length, sitemap: /<loc>/i.test(text), as_online: e.status !== "online" };
    };
    return startJob(s, "check", { environment: e.name, total: once.length, apply: () => ({ result: result() }) });
  })),
  http.post(`${SITES_BASE}/:site/addresses/redirects`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { base: number; redirects: { address: string; to: string }[] };
    const old = changedSince(s, b.base);
    if (old) return old;
    const back = remember(s);
    const files = withRedirects(releaseOf(s, s.environments[0]!.release)!.files, b.redirects.map((r) => ({ from: pathOf(r.address), to: r.to })));
    const made = publish(s, files, b.redirects.length === 1 ? "Added a redirect" : `Added ${b.redirects.length} redirects`);
    return HttpResponse.json({ release: made.number, redirects: b.redirects.length, undo: mockUndo(back) });
  })),
];

/** The two lists in Resources. They stand ahead of the files of Resources itself. */
export const siteTextHandlers = [
  // Only the question for lists: the others are answered by the mocks of Resources.
  http.get("/api/v1/portal/resources/list", ({ request }) => {
    const q = search(request);
    if (q.getAll("f.kind").join() !== "text,doc,csv") return undefined;
    const items = TEXTS.filter(([, name]) => name.includes((q.get("q") ?? "").toLowerCase())).map(([id, filename, size_bytes, kind]) => ({ id, name: "", filename, kind, library: "global", path: "web", size_bytes, updated_at: ago(3000) }));
    return HttpResponse.json({ items, total: items.length, all: items.length, filters: {}, page: 1, per_page: 50 });
  }),
  http.get("/api/v1/resources/:id/content", ({ params }) => {
    const text = LISTS[String(params.id)];
    return text === undefined ? undefined : new HttpResponse(text, { headers: { "Content-Type": "text/plain" } });
  }),
];
