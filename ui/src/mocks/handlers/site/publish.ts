import { http, HttpResponse } from "msw";

import type { UploadedFile } from "@/api/sites/publish";
import { changesOf, filesOf, isPage, addressOfPage, textFile, typeOf, type MockFile } from "../../data/siteFilesOf";
import { ago, ME, publish, releaseOf, remember, type MockSite } from "../../data/siteStore";
import { mockUndo } from "../shared";
import { changedSince, done, forSite, search, SITES_BASE } from "./about";
import { startJob } from "./jobs";

// Publishing files and copying a website (#3383, #3379).

const LIMITS = { files: 20_000, one: 64 * 1024 ** 2, all: 2 * 1024 ** 3 };
/** The files that arrived, by their digest. */
const arrived = new Map<string, Blob>();
const some = (paths: string[]) => ({ total: paths.length, first: paths.slice(0, 200) });

function problemsOf(files: UploadedFile[]) {
  if (files.length > LIMITS.files) return [{ reason: `The release would have ${files.length.toLocaleString("en-US")} files. Up to 20,000 are possible.` }];
  const large = files.filter((f) => f.size > LIMITS.one).map((f) => ({ path: f.path, reason: `It has ${Math.round(f.size / 1024 ** 2)} MB. Each file can have up to 64 MB. Make it smaller, or remove it.` }));
  if (large.length) return large;
  return files.reduce((n, f) => n + f.size, 0) > LIMITS.all ? [{ reason: "Together the files have more than 2 GB." }] : [];
}

const asFiles = (files: UploadedFile[]) => Object.fromEntries(files.map((f): [string, MockFile] => [f.path, { type: typeOf(f.path), size: f.size, sha: f.sha256 }]));
const devFiles = (s: MockSite) => releaseOf(s, s.environments[0]!.release)?.files ?? {};

function start(s: MockSite, files: Record<string, MockFile>, note: string, source: string) {
  const bytes = Object.values(files).reduce((n, f) => n + f.size, 0);
  return startJob(s, "publish", {
    source, total: Object.keys(files).length, bytes,
    apply: () => (note === "fail" ? { status: "failed", error: "The file “src/prices.html” has a mistake: line 14 uses the template “price-list”, but there is no template with this name." } : { release: publish(s, files, note).number }),
  });
}

const SKIPPED = [{ address: "/jobs/apply", reason: "Page not found (404)" }, { address: "/files/catalog-2019.pdf", reason: "The connection was lost" }, { address: "/member", reason: "The website refused to send it (403)" }];
const BUCKETS: Record<string, string[]> = { "web-files": ["campaign-pages", "company-websites", "media"], "data-lake": ["raw", "reports"] };
const FOLDERS = ["store-finder/2026/", "store-finder/2025/", "store-finder/", "spring-sale/"];
const ARCHIVES = [["zip_1", "store-finder-19.zip", 1_500_000, 2], ["zip_2", "store-finder-holidays.zip", 1_400_000, 21], ["zip_3", "press-kit.zip", 120_000_000, 34]] as const;

export const sitePublishHandlers = [
  http.post(`${SITES_BASE}/:site/uploads/compare`, forSite("manage", async (s, request) => {
    const { files } = (await request.json()) as { files: UploadedFile[] };
    const list = changesOf(devFiles(s), asFiles(files));
    const paths = (change: string) => some(list.filter((c) => c.change === change).map((c) => c.path));
    const problems = problemsOf(files);
    return HttpResponse.json({
      release: s.environments[0]!.release, files: files.length, bytes: files.reduce((n, f) => n + f.size, 0), new: paths("added"), changed: paths("changed"), same: files.length - list.filter((c) => c.change !== "deleted").length, missing: paths("deleted"),
      has_start: files.some((f) => f.path === "index.html"), problems, problems_total: problems.length, send: problems.length ? [] : [...new Set(files.map((f) => f.sha256))].filter((sha) => !arrived.has(sha)),
    });
  })),
  http.put(`${SITES_BASE}/:site/uploads/:sha`, forSite("manage", async (_s, request, { sha }) => {
    arrived.set(sha!, await request.blob());
    return done();
  })),
  http.post(`${SITES_BASE}/:site/uploads/publish`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { files: UploadedFile[]; note: string; source: string };
    const files = await Promise.all(b.files.map(async (f): Promise<[string, MockFile]> => {
      const type = typeOf(f.path);
      const text = /^text|json|xml/.test(type) ? await arrived.get(f.sha256)?.text() : undefined;
      return [f.path, { type, size: f.size, sha: f.sha256, text }];
    }));
    return start(s, Object.fromEntries(files), b.note, b.source);
  })),
  http.post(`${SITES_BASE}/:site/publish`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { note: string; archive?: string; from_bucket?: { bucket: string; prefix: string } };
    return start(s, { ...filesOf(s.name, 1), ...filesOf(s.name, 77, true) }, b.note, b.from_bucket ? `${b.from_bucket.bucket}/${b.from_bucket.prefix}` : (ARCHIVES.find(([id]) => id === b.archive)?.[1] ?? "archive.zip"));
  })),
  http.post(`${SITES_BASE}/:site/copy`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { url: string; note: string };
    const files = filesOf("copied", 3);
    const pages = Object.keys(files).filter(isPage);
    const host = b.url.replace(/^https?:\/\//, "").replace(/\/$/, "");
    return startJob(s, "crawl", {
      source: b.url, total: 148, pages: 12, bytes: 3_400_000, skipped_count: 1,
      apply: () => host.startsWith("refuse")
        ? { status: "failed", error: "The website does not allow copying: it answered “403 Forbidden” for its first page." }
        : { pages: pages.length, bytes: 42_000_000, skipped: SKIPPED, skipped_count: SKIPPED.length, forms: [{ page: "/contact", forms: 1 }, { page: "/newsletter", forms: 1 }], release: publish(s, files, b.note || `Copied from ${host}`, { origin: { kind: "website", name: b.url } }).number },
    });
  })),
  http.get(`${SITES_BASE}/:site/forms`, forSite("manage", () => HttpResponse.json({ forms: ["contact-us", "job-application", "newsletter"] }))),
  http.post(`${SITES_BASE}/:site/forms/replace`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { base: number; forms: Record<string, string> };
    const old = changedSince(s, b.base);
    if (old) return old;
    const back = remember(s);
    const files = { ...devFiles(s) };
    Object.entries(b.forms).forEach(([page, form]) => {
      const path = Object.keys(files).find((p) => addressOfPage(p) === page) ?? `${page.slice(1)}.html`;
      files[path] = textFile(path, `<form action="/forms/${form}"></form>`);
    });
    const made = publish(s, files, `Changed the form of ${Object.keys(b.forms).join(", ")}`);
    return HttpResponse.json({ release: made.number, files: Object.keys(b.forms).length, undo: mockUndo(back) });
  })),
  http.get(`${SITES_BASE}/:site/sources/connections`, forSite("manage", () => HttpResponse.json({ items: [{ name: "web-files", description: "Files of the websites" }, { name: "data-lake", description: "" }] }))),
  http.get(`${SITES_BASE}/:site/sources/buckets`, forSite("manage", (_s, request) => HttpResponse.json({ items: BUCKETS[search(request).get("connection") ?? ""] ?? [] }))),
  http.get(`${SITES_BASE}/:site/sources/folders`, forSite("manage", (_s, request) => {
    const at = `${search(request).get("prefix") ?? ""}${search(request).get("starts") ?? ""}`;
    return HttpResponse.json({ items: FOLDERS.filter((f) => f.startsWith(at) && f !== at), more: false });
  })),
  // Only the question for .zip files: the others are answered by the mocks of Resources.
  http.get("/api/v1/portal/resources/list", ({ request }) => {
    const q = search(request);
    const words = (q.get("q") ?? "").toLowerCase();
    if (!words.includes(".zip") || q.get("f.kind") !== "other") return undefined;
    const items = ARCHIVES.filter(([, name]) => words.split(" ").every((w) => name.includes(w))).map(([id, filename, size_bytes, days]) => ({ id, name: "", filename, kind: "other", library: "global", path: "web", size_bytes, updated_at: ago(days * 24 * 60), uploader_email: ME }));
    return HttpResponse.json({ items, total: items.length, all: items.length, filters: {}, page: 1, per_page: 50 });
  }),
];
