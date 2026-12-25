// How a person is shown everywhere (#3278): a round picture with initials in a
// color of their own, and a name.

/** Whether an address is one the platform made for somebody whose own is not confirmed. Nobody has ever seen it. */
export const isUnconfirmed = (email: string | undefined): boolean => Boolean(email?.toLowerCase().endsWith("@unverified.local"));

const NOT_CONFIRMED = " (address not confirmed)";

/** The address of a person as it is read, or what is wrong with it. */
export const sayAddress = (email: string): string => (isUnconfirmed(email) ? "Address not confirmed" : email);

/** The name of a person, or the address when nobody gave one. */
export function sayPerson(name: string | undefined, email: string): string {
  if (!isUnconfirmed(email)) return name || email;
  return name?.endsWith(NOT_CONFIRMED) ? name : `${name || "Somebody"}${NOT_CONFIRMED}`;
}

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
