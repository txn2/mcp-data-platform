import type { UseList } from "@/api/portal/hooks/whoCanOpen";
import { plural } from "@/lib/values";

/** Those that show a thing where it stood, in the order that matters most. */
const SHOWS: Record<string, string> = { site: "site", asset: "asset", collection: "collection" };
const READS: Record<string, string> = { automation: "automation", prompt: "prompt", knowledge_page: "knowledge page", project: "project" };

/** "a", "a and b", "a, b and c". */
const joined = (words: string[]) => (words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`);

const counted = (used: UseList, words: Record<string, string>) =>
  Object.entries(words).map(([kind, word]) => ({ n: used.data.filter((u) => u.kind === kind).length, word })).filter(({ n }) => n > 0);
const said = (of: { n: number; word: string }[]) => joined(of.map(({ n, word }) => plural(n, word)));

/** What others lose when a thing goes: "2 assets show this file and will have an empty space there. …" */
export function sayLoss(used: UseList | undefined, noun: string): string {
  if (!used) return "";
  const empty = counted(used, { site: SHOWS.site!, asset: SHOWS.asset! });
  const away = counted(used, { collection: SHOWS.collection!, ...READS });
  const total = empty.reduce((n, e) => n + e.n, 0);
  return [
    total > 0 && `${said(empty)} ${total === 1 ? "shows" : "show"} this ${noun} and will have a gap in its place.`,
    away.length > 0 && `It ${total > 0 ? "also " : ""}will be removed from ${said(away)}.`,
    used.hidden > 0 && `${plural(used.hidden, "more item", "more items")} you do not have access to also ${used.hidden === 1 ? "uses" : "use"} it.`,
  ].filter(Boolean).join(" ");
}
