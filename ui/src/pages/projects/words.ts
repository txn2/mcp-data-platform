import type { Action } from "@/components/ui/action-menu";
import type { ProjectHeader, ProjectLead, ProjectRow } from "@/api/portal/hooks/projectHeader";

// What the pages of the projects say in the same words.

/** Projects go three levels deep, counted from 0. */
export const DEEPEST = 2;
export const TOO_DEEP = "Projects go three levels deep";
export const NAME_MAX = 120;
export const PURPOSE_MAX = 1000;

export const ROLE_NAMES: Record<string, string> = { lead: "Lead", member: "Member", viewer: "Viewer", admin: "Administrator" };
export const roleName = (role: string) => ROLE_NAMES[role || "admin"] ?? role;

export interface May {
  /** Adds and changes work, pages, files and links. */
  write: boolean;
  /** Changes its name, place and team, and archives it. */
  lead: boolean;
}

/** What the reader may do in a project. An administrator who is not on the team may do everything. */
export function mayDo(role: ProjectRow["role"]): May {
  const lead = role === "lead" || role === "admin" || role === "";
  return { lead, write: lead || role === "member" };
}

const plain = (l: ProjectLead) => l.name || l.persona || l.email || "Not known";

export function sayLeads(leads: ProjectLead[]): string {
  if (leads.length === 0) return "Nobody";
  return leads.length === 1 ? plain(leads[0]!) : `${plain(leads[0]!)} and ${leads.length - 1} more`;
}

export const leadNames = (leads: ProjectLead[], n: number) => leads.slice(0, n).map(plain).join(" and ");

/** Whether the project takes another below it. */
export const takesSubProject = (p: Pick<ProjectRow, "depth">) => p.depth < DEEPEST;

export const toProject = (id: string, rest = "") => `/projects/${encodeURIComponent(id)}${rest}`;

export const toWork = (project: string, ref: string) => toProject(project, `/work/${encodeURIComponent(ref)}`);

/** A page of the project's knowledge, or that page being written. */
export const toPage = (project: string, page: string, edit = false) => toProject(project, `/knowledge/${encodeURIComponent(page)}${edit ? "?edit=1" : ""}`);

/** A name inside a sentence. */
export const shorten = (t: string) => (t.length > 46 ? `${t.slice(0, 44)}…` : t);

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What a part of a project gets from the page around it. */
export interface PartProps {
  project: ProjectHeader;
  may: May;
  /** The address with its search, such as "/projects/p1/work?view=list". */
  location: string;
  onNavigate: Navigate;
}

/** Leaves out what is not possible for this reader. */
export const actions = (...list: (Action | false | undefined)[]): Action[] => list.filter((a): a is Action => Boolean(a));
