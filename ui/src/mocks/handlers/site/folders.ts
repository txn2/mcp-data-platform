import { http, HttpResponse } from "msw";

import { ago, envOf, event, isAdmin, ME, remember, type MockFolder, type MockSite } from "../../data/siteStore";
import { problem, stale } from "../answers";
import { mockUndo } from "../shared";
import { forSite, SITES_BASE } from "./about";

// The folders of Resources a site shows, and the pages made from them (#3390).

const COUNT: Record<string, number> = { "photos of stores": 240, newsroom: 31, "newsroom drafts": 9, "brand and signs": 18, "documentation/opening hours": 4, "website texts": 12, "approved news": 14, "website export": 63 };
const contentOf = (f: { folder: string; state?: string }) => (f.state && f.state !== "open" ? { state: f.state } : { state: "open", files: COUNT[f.folder] ?? 0, examples: ["harbor-street.jpg", "old-mill.jpg", "station-square.jpg"].slice(0, COUNT[f.folder] ?? 0) });

const made = new Map<string, string>();

function pagesOf(s: MockSite) {
  if (!s.folders.some((f) => f.content && f.state === "open")) return [];
  return s.environments.map((e) => {
    const key = `${s.id}/${e.name}`;
    const again = made.get(key);
    const updating = again !== undefined && Date.now() - new Date(again).getTime() < 4_000;
    const failures = s.name === "marketing" && e.name === "dev" ? [{ record: "newsroom drafts/broken.json", line: 14, message: "the text ends early", since: ago(2_900), resource: "res-001" }, { record: "newsroom drafts/no-title.md", message: "a page needs a title", since: ago(2_900) }] : [];
    return { environment: e.name, files: 31, pages: 31 - failures.length, made_at: again && !updating ? again : ago(95), updating, failures };
  });
}

export const foldersView = (s: MockSite) => ({
  items: s.folders.map((f) => ({
    prefix: f.prefix, scope: f.scope, scope_id: f.scope_id, folder: f.folder, content: f.content, added_by: f.addedBy, added_at: f.addedAt, ...contentOf(f),
    own: s.environments.flatMap((e) => e.own.filter((o) => o.prefix === f.prefix).map((o) => ({ environment: e.name, scope: o.scope, scope_id: o.scope_id, folder: o.folder, content: o.content, ...contentOf(o) }))),
  })),
  pages: pagesOf(s), version: String(s.version), most: 20,
});

const edit = (change: (s: MockSite, f: MockFolder) => Response | undefined, action: string) =>
  forSite("manage", async (s, request) => {
    const old = stale(request, s.version, ME);
    if (old) return old;
    const b = (await request.json()) as MockFolder;
    if (!isAdmin() && envOf(s, "prod")?.requiresApproval) return problem(422, "Changes to prod need an approval. Ask an administrator to change the folder.");
    const back = remember(s);
    const refused = change(s, b);
    if (refused) return refused;
    s.version += 1;
    s.environments.forEach((e) => made.set(`${s.id}/${e.name}`, new Date().toISOString()));
    s.events.push(event(0, "settings", action, { detail: b.prefix }));
    return HttpResponse.json({ ...foldersView(s), undo: mockUndo(back) });
  });

export const siteFolderHandlers = [
  http.get(`${SITES_BASE}/:site/folders`, forSite("manage", (s) => HttpResponse.json(foldersView(s)))),
  http.post(`${SITES_BASE}/:site/folders/add`, edit((s, b) => {
    if (s.folders.some((f) => f.prefix === b.prefix)) return problem(422, `The site shows another folder at ${b.prefix} already.`);
    if (s.folders.length >= 20) return problem(422, "A site can show at most 20 folders.");
    s.folders.push({ ...b, state: "open", addedBy: ME, addedAt: new Date().toISOString() });
    return undefined;
  }, "folder_added")),
  http.post(`${SITES_BASE}/:site/folders/change`, edit((s, b) => {
    s.folders = s.folders.map((f) => (f.prefix === b.prefix ? { ...f, ...b, state: "open" } : f));
    return undefined;
  }, "folder_changed")),
  http.post(`${SITES_BASE}/:site/folders/remove`, edit((s, b) => {
    s.folders = s.folders.filter((f) => f.prefix !== b.prefix);
    s.environments.forEach((e) => (e.own = e.own.filter((o) => o.prefix !== b.prefix)));
    return undefined;
  }, "folder_removed")),
];
