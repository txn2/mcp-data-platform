import type { AccessEntry, AccessWay, PersonAccess } from "@/api/sites/access";
import { listed } from "@/lib/peopleWords";
import { quoted } from "../words";

// What somebody can do with a site, and why, in words (#3396).

type Can = Pick<AccessWay, "level" | "environments">;

/** "Can manage", "Can view dev and stage". */
export const sayCan = (way: Can & { kind?: AccessWay["kind"] }) => (way.kind === "owner" ? "Owner" : way.level === "manage" ? "Can manage" : `Can view ${listed(way.environments)}`);
/** "can manage it", "can open dev and stage". */
export const sayStill = (way: Can) => (way.level === "manage" ? "manage this site" : `open ${listed(way.environments)}`);

const ROLES: Record<string, string> = { lead: "a Lead", member: "a Member", viewer: "a Viewer" };

/** Why somebody has access: "Has the persona “Store manager”". */
export function sayWhy(way: AccessWay, personaName: (id: string) => string): string {
  switch (way.kind) {
    case "owner": return "Owns the site";
    case "administrator": return "Is an administrator";
    case "persona": return `Has the persona ${quoted(personaName(way.persona ?? ""))}`;
    case "organization": return "Is in the organization";
    case "team": return way.project_name ? `Is ${ROLES[way.role ?? ""] ?? "on the team"} in the project ${quoted(way.project_name)}` : "Is on the team of a project you do not have access to";
    default: return "Added individually";
  }
}

export const lowered = (words: string) => words.charAt(0).toLowerCase() + words.slice(1);

/** All that several ways together allow. */
export function together(ways: AccessWay[], all: string[]): Can & { level: PersonAccess["level"] & string } {
  if (ways.some((w) => w.level === "manage")) return { level: "manage", environments: all };
  return { level: "view", environments: all.filter((e) => ways.some((w) => w.environments.includes(e))) };
}

/** How an entry is named: "the team of Spring sale". */
export function entryName(e: AccessEntry, person: string, personaName: (id: string) => string): string {
  if (e.kind === "team") return e.project_name ? `the team of ${e.project_name}` : "the team of a project you do not have access to";
  if (e.kind === "organization") return "everyone in the organization";
  return e.kind === "persona" ? `the persona ${quoted(personaName(e.persona ?? ""))}` : person;
}
