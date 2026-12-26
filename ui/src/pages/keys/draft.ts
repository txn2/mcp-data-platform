import type { ApiKey, KeyWishes } from "@/api/admin/hooks/apiKeys";
import type { Difference } from "@/components/patterns/SavedFirst";
import { sayDate } from "@/lib/values";
import { endsText, rolesText } from "./words";

/** What a person fills in for a key. */
export interface KeyDraft {
  name: string;
  whose: "program" | "person";
  owner: string | null;
  description: string;
  contact: string | null;
  /** What a program's key can do is given by a persona or by roles. */
  by: "persona" | "roles";
  persona: string | null;
  roles: string[];
  /** A person's key does what its owner can, or has roles of its own. */
  as: "owner" | "own";
  ends: EndChoice;
  day: string;
}

export type EndChoice = "keep" | "24h" | "7d" | "30d" | "90d" | "1y" | "day" | "never";

export const NEW_KEY: KeyDraft = { name: "", whose: "program", owner: null, description: "", contact: null, by: "persona", persona: null, roles: [], as: "owner", ends: "90d", day: "" };

export const draftOf = (k: ApiKey): KeyDraft => ({
  ...NEW_KEY,
  name: k.name, whose: k.belongs_to, owner: k.owner?.email ?? null, description: k.description, contact: k.contact ?? null,
  by: "roles", roles: k.roles, as: k.roles.length > 0 ? "own" : "owner", ends: "keep",
});

const DAYS: Partial<Record<EndChoice, number>> = { "24h": 1, "7d": 7, "30d": 30, "90d": 90, "1y": 365 };

/** The day a choice comes to, for a sentence. */
export function endDay(ends: EndChoice, now = new Date()): string | null {
  const days = DAYS[ends];
  return days ? sayDate(new Date(now.getTime() + days * 86_400_000), now) : null;
}

/** Whether a day is after today, for the reader. */
export function isLater(day: string, now = new Date()): boolean {
  const today = `${now.getFullYear()}-${`${now.getMonth() + 1}`.padStart(2, "0")}-${`${now.getDate()}`.padStart(2, "0")}`;
  return day > today;
}

const rights = (d: KeyDraft): Pick<KeyWishes, "persona" | "roles"> => {
  if (d.whose === "person") return { roles: d.as === "own" ? d.roles : [] };
  return d.by === "persona" && d.persona ? { persona: d.persona } : { roles: d.roles };
};

/** What the server is asked about what the key could do, once enough is chosen. */
export function previewOf(d: KeyDraft): Pick<KeyWishes, "owner" | "persona" | "roles"> {
  if (d.whose === "program") return d.by === "persona" ? { persona: d.persona ?? undefined } : { roles: d.roles };
  if (!d.owner || (d.as === "own" && d.roles.length === 0)) return {};
  return { owner: d.owner, roles: d.as === "own" ? d.roles : undefined };
}

export const wishOf = (d: KeyDraft): KeyWishes & { name: string } => ({
  name: d.name.trim(), description: d.description.trim(), ends: d.ends === "day" ? d.day : d.ends, ...rights(d),
  ...(d.whose === "person" ? { owner: d.owner ?? undefined } : { contact: d.contact ?? "" }),
});

const same = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

/** Only what differs from the key as it is. */
export function changesOf(k: ApiKey, d: KeyDraft): Partial<KeyWishes> {
  const wish = wishOf(d);
  const out: Partial<KeyWishes> = {};
  if (wish.description !== k.description) out.description = wish.description;
  if (d.whose === "program" && (wish.contact ?? "") !== (k.contact ?? "")) out.contact = wish.contact;
  if (wish.persona) out.persona = wish.persona;
  else if (!same(wish.roles ?? [], k.roles)) out.roles = wish.roles;
  if (d.ends !== "keep") out.ends = wish.ends;
  return out;
}

/** What somebody else changed meanwhile. */
export function differences(was: ApiKey, now: ApiKey): Difference[] {
  return [
    was.description !== now.description && { label: "What it is for", theirs: now.description || "Nothing" },
    was.contact !== now.contact && { label: "Who to ask", theirs: now.contact || "Not set" },
    !same(was.roles, now.roles) && { label: "Roles", theirs: rolesText(now) },
    was.expires_at !== now.expires_at && { label: "Ends", theirs: endsText(now) },
  ].filter((d) => d !== false);
}
