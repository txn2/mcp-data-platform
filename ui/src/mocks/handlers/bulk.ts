import { http, HttpResponse } from "msw";
import type { TagPage, TagRow } from "@/api/portal/hooks/bulk";
import { mockAssets } from "../data/assets";

// The tags a person can put on an asset: GET /api/v1/portal/tags (#2508).

const PORTAL = "/api/v1/portal";

/** The tags on the mock assets, compared without case, most carried first. */
export function tagRows(prefix: string): TagRow[] {
  const groups = new Map<string, Map<string, number>>();
  const lowerPrefix = prefix.trim().toLowerCase();
  for (const a of mockAssets) {
    for (const t of new Set(a.tags ?? [])) {
      const key = t.toLowerCase();
      if (!key.startsWith(lowerPrefix)) continue;
      const spellings = groups.get(key) ?? new Map<string, number>();
      spellings.set(t, (spellings.get(t) ?? 0) + 1);
      groups.set(key, spellings);
    }
  }
  const rows: TagRow[] = [];
  for (const [key, spellings] of groups) {
    const list = [...spellings.entries()]
      .map(([tag, count]) => ({ tag, count }))
      .sort((x, y) => y.count - x.count || x.tag.localeCompare(y.tag));
    const count = mockAssets.filter((a) => (a.tags ?? []).some((t) => t.toLowerCase() === key)).length;
    rows.push({ tag: list[0]!.tag, count, spellings: list });
  }
  return rows.sort((x, y) => y.count - x.count || x.tag.localeCompare(y.tag));
}

function page(prefix: string, limit: number): TagPage {
  const rows = tagRows(prefix);
  return { tags: rows.slice(0, limit), total: rows.length };
}

export const bulkHandlers = [
  http.get(`${PORTAL}/tags`, ({ request }) => {
    const url = new URL(request.url);
    return HttpResponse.json(page(url.searchParams.get("prefix") ?? "", Number(url.searchParams.get("limit") ?? 50)));
  }),
];
