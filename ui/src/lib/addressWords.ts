// What an address that leads nowhere was probably meant to open (#3294).

/** Something with an address and a name, such as a section of the portal. */
export interface Named {
  path: string;
  label: string;
}

/** How many letters must be changed, added or taken out to make b of a. */
export function lettersApart(a: string, b: string): number {
  let above = Array.from({ length: b.length + 1 }, (_, j) => j);
  for (let i = 1; i <= a.length; i++) {
    const row = [i];
    for (let j = 1; j <= b.length; j++) {
      row.push(Math.min(above[j]! + 1, row[j - 1]! + 1, above[j - 1]! + (a[i - 1] === b[j - 1] ? 0 : 1)));
    }
    above = row;
  }
  return above[b.length]!;
}

const spelled = (s: string) => s.toLowerCase().replace(/\s+/g, "-");
const SHORTEST = 3;
const LONGEST = 40;
const NEAR = 2;

/** The sections whose name or address the first part of a path nearly spells. */
export function nearSections<T extends Named>(path: string, sections: readonly T[]): T[] {
  const first = spelled(path.split(/[/?#]/)[1] ?? "");
  // A short name is a letter or two from anything, and a long one from nothing.
  if (first.length < SHORTEST || first.length > LONGEST) return [];
  const near = (name: string) => name.length > SHORTEST && lettersApart(first, name) <= NEAR;
  return sections.filter((s) => near(spelled(s.label)) || near(s.path.slice(1)));
}

/** A part of an address as it was typed, or as it stands when it cannot be read. */
export function readable(part: string): string {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
}

const IDENTIFIER = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}(?:-|$)|^[0-9a-f]{8}(?:-|$)/i;
const MOST_WORDS = 4;
const MOST_LETTERS = 80;

/** Up to four words of what stands after the section, without its identifier. */
export function wordsOf(path: string): string {
  const part = path.split(/[?#]/)[0]!.split("/")[2] ?? "";
  const words = readable(part).replace(IDENTIFIER, "").split(/[-_\s]+/).filter(Boolean);
  return words.slice(0, MOST_WORDS).join(" ").slice(0, MOST_LETTERS);
}
