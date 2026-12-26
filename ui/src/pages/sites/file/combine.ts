import { compareLines } from "@/lib/compare";

// Puts two versions of a text together that both started from the same one
// (#3389). Where both changed the same lines, a person chooses.

export interface Clash {
  /** The line of my text where it starts, counted from 1. */
  at: number;
  mine: string[];
  theirs: string[];
}
export interface Combined {
  parts: (string[] | Clash)[];
  /** Changes that only one of the two made. */
  settled: number;
  clashes: Clash[];
}

/** Which line of `after` each line of `before` that stayed is. */
function kept(before: string, after: string): Map<number, number> {
  const pairs = new Map<number, number>();
  for (const l of compareLines(before, after)) if (l.mark === "same") pairs.set(l.before! - 1, l.after! - 1);
  return pairs;
}

const same = (a: string[], b: string[]) => a.length === b.length && a.every((l, i) => l === b[i]);

export function combine(base: string, mine: string, theirs: string): Combined {
  const [b, m, t] = [base.split("\n"), mine.split("\n"), theirs.split("\n")];
  const [inMine, inTheirs] = [kept(base, mine), kept(base, theirs)];
  const out: Combined = { parts: [], settled: 0, clashes: [] };
  let [i, j, k] = [0, 0, 0];
  /** What stands before the next line all three have. */
  const between = (bi: number, mi: number, ti: number) => {
    const [x, y, z] = [b.slice(i, bi), m.slice(j, mi), t.slice(k, ti)];
    if (same(y, x) && same(z, x)) out.parts.push(y);
    else if (same(y, x) || same(z, x) || same(y, z)) {
      out.settled++;
      out.parts.push(same(y, x) ? z : y);
    } else {
      const clash = { at: j + 1, mine: y, theirs: z };
      out.clashes.push(clash);
      out.parts.push(clash);
    }
  };
  b.forEach((line, x) => {
    const [mi, ti] = [inMine.get(x), inTheirs.get(x)];
    if (mi === undefined || ti === undefined) return;
    between(x, mi, ti);
    out.parts.push([line]);
    [i, j, k] = [x + 1, mi + 1, ti + 1];
  });
  between(b.length, m.length, t.length);
  return out;
}

export type Choice = "mine" | "theirs" | "both";

/** The text with a choice for each place both changed. */
export function chosen({ parts, clashes }: Combined, choices: Choice[]): string {
  const pick = (c: Clash) => {
    const choice = choices[clashes.indexOf(c)];
    if (choice === "theirs") return c.theirs;
    return choice === "both" ? [...c.mine, ...c.theirs] : c.mine;
  };
  return parts.flatMap((p) => (Array.isArray(p) ? p : pick(p))).join("\n");
}
