import type { SearchHit } from "@/api/portal/types";

// The order the server gives a search's results (#3589, pkg/knowledge): how each
// matches, then what it is, then its score.

const KINDS = [["knowledge_pages", "assets", "scripts", "prompts", "resources", "attributes"], ["work", "catalog", "governance", "connections", "endpoints", "tools", "insights"], ["memory", "feedback", "calls", "sessions"]];
/** What nobody gave a name: its first line is text. */
const UNNAMED = new Set(["insights", "memory", "calls", "sessions"]);
const STEPS = ["name", "name_part", "text", "meaning"] as const;

function matchOf(hit: SearchHit, words: string[]): SearchHit["match"] {
  if (words.length === 0) return undefined;
  const text = hit.text.toLowerCase();
  const name = UNNAMED.has(hit.source) ? "" : text.split("\n")[0]!;
  const held = words.filter((w) => name.includes(w)).length;
  if (held === words.length) return "name";
  if (held * 2 > words.length) return "name_part";
  return words.every((w) => text.includes(w)) ? "text" : "meaning";
}

/** Groups in the order of their best hits, each hit with how it matches and its rank. */
export function inServerOrder<G extends { source: string; hits: SearchHit[] }>(groups: G[], q: string): G[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  const matched = groups.map((g) => ({ ...g, hits: g.hits.map((h): SearchHit => ({ ...h, match: matchOf(h, words) })) }));
  const step = (h: SearchHit) => (h.match ? STEPS.indexOf(h.match) : 0);
  const kind = (h: SearchHit) => KINDS.findIndex((k) => k.includes(h.source));
  const all = matched.flatMap((g) => g.hits).sort((a, b) => step(a) - step(b) || kind(a) - kind(b) || b.score - a.score);
  const ranked = matched.map((g) => ({ ...g, hits: g.hits.map((h) => ({ ...h, rank: all.indexOf(h) + 1 })).sort((a, b) => a.rank - b.rank) }));
  return ranked.sort((a, b) => a.hits[0]!.rank - b.hits[0]!.rank);
}
