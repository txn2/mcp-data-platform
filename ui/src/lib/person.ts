// How a person is shown everywhere (#3278): a round picture with initials in a
// color of their own, and a name.

const COLORS = 6;

/** Which of the six person colors someone has, the same one every time. */
export function personColor(key: string): number {
  let sum = 0;
  for (const c of key.toLowerCase()) sum += c.codePointAt(0) ?? 0;
  return (sum % COLORS) + 1;
}

const first = (word: string) => [...word][0] ?? "";

/** The letters in the picture: of the first and last name, or one of an address. */
export function personInitials(name: string | undefined, email: string): string {
  const words = (name ?? "").trim().split(/\s+/).filter(Boolean);
  if (words.length > 1) return (first(words[0]!) + first(words[words.length - 1]!)).toUpperCase();
  return first(words[0] ?? email).toUpperCase() || "?";
}
