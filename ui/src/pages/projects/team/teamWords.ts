import type { LineRef, Shift, Standing, TeamLine } from "@/api/portal/hooks/projectTeam";
import type { ProjectRole } from "@/api/portal/hooks/projects";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { roleName } from "../words";

// What the team of a project says in the same words.

export const ROLES: { value: ProjectRole; label: string; help: string }[] = [
  { value: "lead", label: "Lead", help: "Changes everything: the details, the team, the work" },
  { value: "member", label: "Member", help: "Adds and changes work, pages, files and links" },
  { value: "viewer", label: "Viewer", help: "Reads everything and comments" },
];
const RANK: Record<string, number> = { viewer: 1, member: 2, lead: 3 };
export const rankOf = (role = "") => RANK[role] ?? 0;

export const aRole = (role = "") => `a ${roleName(role)}`;
export const lineKey = (l: LineRef) => (l.email ? l.email.toLowerCase() : `persona:${l.persona}`);

/** Leads first, then by name. */
export const inOrder = (lines: TeamLine[]) => [...lines].sort((a, b) => rankOf(b.role) - rankOf(a.role) || Number(Boolean(a.persona)) - Number(Boolean(b.persona)) || compareNames(a.name ?? a.email ?? "", b.name ?? b.email ?? ""));

export const isOnlyLead = (l: TeamLine, own: TeamLine[]) => Boolean(l.email) && l.role === "lead" && own.filter((o) => o.email && o.role === "lead").length === 1;

/** "5 people: 2 Leads, 2 Members, 1 Viewer." */
export function sayTeam(own: TeamLine[]): { people: string; roles: string } {
  const people = own.filter((l) => l.email);
  const roles = ROLES.map((r) => [people.filter((l) => l.role === r.value).length, r.label] as const).filter(([n]) => n > 0).map(([n, label]) => plural(n, label));
  return { people: plural(people.length, "person", "people"), roles: roles.join(", ") };
}

/** Names what a role comes from: "through “Store openings”". */
export function sayFrom(s: Standing, here: string, personaName: (p: string) => string): string {
  const place = s.hidden_above ? "a project above" : s.project_id && s.project_id !== here ? `“${s.project_name}”` : "";
  if (s.persona) return `because everyone in ${personaName(s.persona)} is one${place && ` in ${place}`}`;
  return place && `through ${place}`;
}

export function names(all: string[]): string {
  if (all.length > 3) return `${all.slice(0, 2).join(", ")} and ${all.length - 2} more`;
  return all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${all[all.length - 1]}` : (all[0] ?? "");
}

export const shiftName = (s: Shift) => s.name || s.email;

/** The change takes the reader's own Lead role away. */
export const losesLead = (you?: Shift) => you?.now.role === "lead" && you.then.role !== "lead";
