import type { AddressSeen, PersonRow } from "@/api/admin/types";

// The words the People pages show for a person (#2269, #2882, #2883).

/** displayName is the person's name, else their primary address. */
export function displayName(p: Pick<PersonRow, "first_name" | "last_name" | "primary_email" | "email">): string {
  const name = [p.first_name, p.last_name].filter(Boolean).join(" ");
  return name || p.primary_email || p.email;
}

/** shortName is what a sentence calls the person: their first name or address. */
export function shortName(p: Pick<PersonRow, "first_name" | "primary_email" | "email">): string {
  return p.first_name || p.primary_email || p.email;
}

/** day is a date as "Dec 1". */
export function day(at?: string): string {
  if (!at) return "";
  return new Date(at).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

/** lastSignIn is when the person last signed in, in words. */
export function lastSignIn(at: string | undefined, now: Date = new Date()): string {
  if (!at) return "Not signed in yet";
  const then = new Date(at);
  const minutes = Math.floor((now.getTime() - then.getTime()) / 60000);
  if (minutes < 60) return minutes <= 1 ? "Just now" : `${minutes} minutes ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return hours === 1 ? "1 hour ago" : `${hours} hours ago`;
  const days = Math.floor(hours / 24);
  if (days === 1) return "Yesterday";
  if (days < 7) return `${days} days ago`;
  return day(at);
}

/** comesFrom says where the person's personas come from. */
export function comesFrom(p: PersonRow): string {
  if (p.source === "no_access") {
    const by = p.no_access?.by ? `Set by ${p.no_access.by}` : "Set by an administrator";
    return p.no_access?.at ? `${by} on ${day(p.no_access.at)}` : by;
  }
  if (p.source === "assigned") return assignedFrom(p);
  if (p.identity_provider_roles.length === 0) {
    return p.signed_in ? "Identity provider sent no roles" : "No identity provider roles yet";
  }
  if (p.personas.length === 0) return "Identity provider roles grant no persona";
  return `Identity provider roles ${p.identity_provider_roles.join(", ")}`;
}

/** assignedFrom is comesFrom for a person with personas assigned here (#3561). */
function assignedFrom(p: PersonRow): string {
  const held = (r: { name: string }) => p.personas.some((h) => h.name === r.name);
  const missing = p.assigned_personas.filter((r) => !held(r)).length;
  const fromIdp = p.identity_provider_personas.some(held);
  if (missing === 0) return fromIdp ? "Identity provider and assigned here" : "Assigned here";
  const why = p.email_verified === false ? ": address not verified" : "";
  return `${fromIdp ? "Identity provider. " : ""}${missing} assigned, not applied${why}`;
}

/** nameList is names in a sentence: "A", "A and B", "A, B and C". */
export function nameList(names: string[]): string {
  if (names.length < 2) return names.join("");
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

/** removeAssignedText says what removing a person's assigned personas takes and leaves. */
export function removeAssignedText(p: PersonRow): string {
  const label = (r: { name: string; display_name: string }) => r.display_name || r.name;
  const gone = p.assigned_personas.map(label);
  const kept = p.identity_provider_personas.map(label);
  const name = shortName(p);
  const removed = `${nameList(gone)} ${gone.length === 1 ? "is" : "are"} removed.`;
  if (kept.length > 0) return `${removed} ${name} keeps ${nameList(kept)}, from the identity provider.`;
  return `${removed} The identity provider grants ${name} no persona, so ${name} will have no access until their roles change.`;
}

/** seenLines are what the platform found for an address it refused. */
export function seenLines(s: AddressSeen): string[] {
  const out: string[] = [];
  if (s.person) out.push("It is a person's address.");
  if (s.alias) out.push("It already signs in as someone.");
  if (s.primary) out.push("It is someone's primary address.");
  if (s.signed_in) out.push(s.last_seen_at ? `It signed in on ${day(s.last_seen_at)}.` : "It has signed in.");
  if (s.bound_keys > 0) out.push(s.bound_keys === 1 ? "A key is bound to it." : `${s.bound_keys} keys are bound to it.`);
  if (s.shares > 0) out.push(s.shares === 1 ? "It is the recipient of 1 active share." : `It is the recipient of ${s.shares} active shares.`);
  return out;
}
