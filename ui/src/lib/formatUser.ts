import { sayPerson } from "./person";

export type PrincipalKind = "user" | "script" | "apikey";

export interface Principal {
  kind: PrincipalKind;
  /** The script or key name. The raw id for a person. */
  name: string;
  /** The address the principal acts for, when one is known. */
  email?: string;
}

const KIND_PREFIXES: ReadonlyArray<readonly [string, PrincipalKind]> = [
  ["script:", "script"],
  ["apikey:", "apikey"],
];

// An API key that configured no address authenticates as <name>@apikey.local
// (pkg/auth's SyntheticEmail): an identity rather than a mailbox, and one that
// only repeats the name already on screen. A key configured with a real
// address keeps it, because that address is a person who is accountable for
// the key.
const SYNTHETIC_APIKEY_SUFFIX = "@apikey.local";

/** Split a user id into the principal it names. */
export function parsePrincipal(userId: string, email?: string): Principal {
  for (const [prefix, kind] of KIND_PREFIXES) {
    if (userId.startsWith(prefix)) {
      const name = userId.slice(prefix.length);
      return { kind, name, email: email?.endsWith(SYNTHETIC_APIKEY_SUFFIX) ? undefined : email };
    }
  }
  return { kind: "user", name: userId, email };
}

/**
 * Render a principal as one line: a person by their address, an automation by
 * its kind and name followed by whoever it acts for.
 */
export function formatUser(userId: string, email?: string): string {
  return labelOf(parsePrincipal(userId, email));
}

/**
 * The part of an automation's label that follows its kind: the name and the
 * address it acts for. Where the kind is drawn as a badge rather than written
 * out, this is the text beside it.
 */
export function principalDetail(principal: Principal): string {
  return principal.email ? `${principal.name} - ${sayPerson("", principal.email)}` : principal.name;
}

function labelOf(principal: Principal): string {
  if (principal.kind === "user") return principal.email ? sayPerson("", principal.email) : shortenId(principal.name);
  return `${principal.kind}: ${principalDetail(principal)}`;
}

// A person with no address on the record is left with their subject, which is
// a UUID. It is truncated rather than shown whole: it identifies the row
// against the facet without putting an opaque identifier across the column.
function shortenId(userId: string): string {
  if (/^[0-9a-f]{8}-/.test(userId)) return userId.slice(0, 8) + "…";
  return userId;
}
