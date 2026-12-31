// How a list is searched by words, and which match comes first: the rule of the
// server (internal/listquery/match.go), for the rows a page has read already
// (#3734). Both sides are tested with internal/listquery/testdata/searches.json.

/** The person a thing belongs to. They are found by name, or by the address as far as its @. */
export interface Owner {
  address?: string;
  name?: string;
}

/** What a thing is found by. */
export interface Findable {
  /** What it is called. The best match among the names comes first. */
  names: string[];
  text?: (string | undefined)[];
  owners?: Owner[];
}

const wordsOf = (typed: string) => typed.toLowerCase().split(/\s+/).filter(Boolean);

/** What follows the @ is the same for everybody of one company, so only a word with an @ is compared with it. */
const hasOwner = ({ address = "", name = "" }: Owner, word: string) => [address, name].some((text) => (word.includes("@") ? text : text.split("@")[0]!).toLowerCase().includes(word));

function matches({ names, text = [], owners = [] }: Findable, words: string[]): boolean {
  const all = [...names, ...text].join("\n").toLowerCase();
  return words.every((w) => all.includes(w) || owners.some((o) => hasOwner(o, w)));
}

/** How well the names answer what was typed: one is it, one starts with it, they hold each word, none of these. */
function rankOf(names: string[], words: string[]): number {
  const typed = words.join(" ");
  const low = names.map((n) => n.toLowerCase());
  if (low.includes(typed)) return 0;
  if (low.some((n) => n.startsWith(typed))) return 1;
  const all = low.join("\n");
  return words.every((w) => all.includes(w)) ? 2 : 3;
}

/** The rows that hold each word typed. The best match is first, and rows that match equally well keep their order. */
export function findRows<R>(rows: R[], typed: string, by: (row: R) => Findable, bestFirst = true): R[] {
  const words = wordsOf(typed);
  const held = rows.map((row) => ({ row, by: by(row) })).filter((r) => matches(r.by, words));
  if (bestFirst && words.length > 0) {
    const ranks = new Map(held.map((r) => [r, rankOf(r.by.names, words)]));
    held.sort((a, b) => ranks.get(a)! - ranks.get(b)!);
  }
  return held.map(({ row }) => row);
}
