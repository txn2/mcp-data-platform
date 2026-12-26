import { http, HttpResponse } from "msw";

import type { Tag } from "@/api/admin/hooks/tags";
import { liveAssets } from "../data/assetStore";
import { mockList, type MockList } from "../serverList";
import { problem } from "./answers";
import { mockUndo } from "./shared";

// The tags on every asset (#3452): GET /admin/tags/list, and what changes them.

const ADMIN = "/api/v1/admin/tags";
const low = (tag: string) => tag.trim().toLowerCase();

/** One letter more, less or different, or two that changed places. */
function near(a: string, b: string): boolean {
  if (a === b || a.length < 4 || b.length < 4 || Math.abs(a.length - b.length) > 1 || a.replace(/\D/g, "") !== b.replace(/\D/g, "")) return false;
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  const [x, y] = [a.slice(i), b.slice(i)];
  return x.slice(1) === y.slice(1) || x.slice(1) === y || x === y.slice(1) || (x[0] === y[1] && x[1] === y[0] && x.slice(2) === y.slice(2));
}

function allTags(): Tag[] {
  const ways = new Map<string, Map<string, number>>();
  for (const t of liveAssets().flatMap((a) => a.tags ?? [])) {
    const way = ways.get(low(t)) ?? new Map<string, number>();
    ways.set(low(t), way.set(t, (way.get(t) ?? 0) + 1));
  }
  const tags = [...ways.values()].map((way): Tag => {
    const spellings = [...way].map(([tag, count]) => ({ tag, count })).sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
    return { tag: spellings[0]!.tag, count: carrying([spellings[0]!.tag]).length, spellings };
  }).sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
  return tags.map((t, i) => ({ ...t, looks_like: tags.slice(0, i).find((o) => near(low(o.tag), low(t.tag)))?.tag }));
}

const carrying = (tags: string[]) => liveAssets().filter((a) => (a.tags ?? []).some((t) => tags.map(low).includes(low(t))));

const LIST: MockList<Tag> = {
  text: (t) => t.spellings.map((s) => s.tag),
  filters: {
    looks_like: (t) => (t.looks_like ? ["yes"] : []),
    many_ways: (t) => (t.spellings.length > 1 ? ["yes"] : []),
    one_asset: (t) => (t.count === 1 ? ["yes"] : []),
  },
  sorts: {
    assets: (a, b) => a.count - b.count,
    name: (a, b) => a.tag.localeCompare(b.tag),
    spellings: (a, b) => a.spellings.length - b.spellings.length,
    looks_like: (a, b) => (a.looks_like ?? "~").localeCompare(b.looks_like ?? "~"),
  },
};

/** Writes these tags as another one on every asset, or takes them off. */
function change(tags: string[], into?: string) {
  if (into !== undefined && !into.trim()) return problem(400, "a tag needs a name");
  const assets = carrying(tags);
  const before = assets.map((a) => ({ a, tags: a.tags }));
  const off = new Set([...tags, ...(into ? [into] : [])].map(low));
  for (const a of assets) {
    const at = a.tags.findIndex((t) => off.has(low(t)));
    a.tags = a.tags.flatMap((t, i) => (off.has(low(t)) ? (i === at && into ? [into] : []) : [t]));
  }
  return HttpResponse.json({ tag: into ?? "", moved: assets.length, undo: mockUndo(() => before.forEach(({ a, tags: was }) => { a.tags = was; })) });
}

const sent = async <T,>(request: Request) => (await request.json()) as T;

export const tagHandlers = [
  http.get(`${ADMIN}/list`, ({ request }) => mockList(request, allTags(), LIST)),
  http.post(`${ADMIN}/count`, async ({ request }) => HttpResponse.json({ assets: carrying((await sent<{ tags: string[] }>(request)).tags).length })),
  http.post(`${ADMIN}/rename`, async ({ request }) => { const { from, to } = await sent<{ from: string; to: string }>(request); return change([from], to); }),
  http.post(`${ADMIN}/merge`, async ({ request }) => { const { from, into } = await sent<{ from: string[]; into: string }>(request); return change([...from, into], into); }),
  http.post(`${ADMIN}/remove`, async ({ request }) => change((await sent<{ tags: string[] }>(request)).tags)),
];
