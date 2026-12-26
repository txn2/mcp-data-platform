// The one ordering every list of named things in the portal uses (#2389):
// case-insensitive, accents next to their base letter, and numbers compared
// by value, so `conn-2` comes before `conn-10`. Pickers sort on the label
// they display, not on the key the server sorted by.
//
// The lint rule `local/no-bare-name-sort` (ui/eslint-rules) refuses a bare
// `.sort()` and `localeCompare` elsewhere in src, so a new picker reaches for
// these helpers instead of the code-unit order a bare sort gives.

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

/** Compares two strings by code unit: for keys, ids and ISO timestamps, never for names. */
export function compareOrdinal(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

/**
 * Compares two names for display order. Names the collator holds equal
 * ("a" and "A") fall back to code-unit order, so the order is total and two
 * sorts of the same list always agree.
 */
export function compareNames(a: string, b: string): number {
  return collator.compare(a, b) || compareOrdinal(a, b);
}

/** A comparator ordering items by the name `key` reads from each. */
export function byName<T>(key: (item: T) => string): (a: T, b: T) => number {
  return (a, b) => compareNames(key(a), key(b));
}

/** A new array of the names in display order; the input is not changed. */
export function sortNames(names: Iterable<string>): string[] {
  return Array.from(names).sort(compareNames);
}
