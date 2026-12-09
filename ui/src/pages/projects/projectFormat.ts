import { ApiError } from "@/api/portal/client";
import type { ProjectKind, ProjectRole } from "@/api/portal/hooks/projects";

/** The words a role is shown in. */
export const ROLE_LABEL: Record<ProjectRole, string> = { lead: "Lead", member: "Member", viewer: "Viewer" };

/** errorText is the sentence a refused change shows: the server's own. */
export function errorText(e: unknown, fallback: string): string {
  if (e instanceof ApiError && e.message) return e.message;
  if (e instanceof Error && e.message) return e.message;
  return fallback;
}

/** formatDate shows a time as a short date, "" for none. */
export function formatDate(v: unknown): string {
  if (typeof v !== "string" || !v) return "";
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
}

/** The sections of linked work, in the order the Overview shows them, and the kinds each holds. */
export const SECTIONS: { title: string; kinds: ProjectKind[]; noun: string }[] = [
  { title: "Sites", kinds: ["site"], noun: "site" },
  { title: "Applications", kinds: ["application"], noun: "application" },
  { title: "Automations", kinds: ["automation"], noun: "automation" },
  { title: "Assets and collections", kinds: ["asset", "collection"], noun: "asset or collection" },
  { title: "Knowledge pages", kinds: ["knowledge_page"], noun: "knowledge page" },
  { title: "Resource folders", kinds: ["resource_folder"], noun: "resource folder" },
  { title: "Connections", kinds: ["connection"], noun: "connection" },
  { title: "Prompts", kinds: ["prompt"], noun: "prompt" },
];

/** What each kind's id is, for the Link dialog. */
export const KIND_ID_HINT: Record<ProjectKind, string> = {
  site: "The site's name",
  application: "The application's name",
  automation: "The automation's id",
  asset: "The asset's id",
  collection: "The collection's id",
  knowledge_page: "The page's id",
  resource_folder: "The library and folder, as persona/analyst/reports or global/reports",
  prompt: "The prompt's name",
  connection: "The connection's name",
};

export const KIND_LABEL: Record<ProjectKind, string> = {
  site: "Site",
  application: "Application",
  automation: "Automation",
  asset: "Asset",
  collection: "Collection",
  knowledge_page: "Knowledge page",
  resource_folder: "Resource folder",
  prompt: "Prompt",
  connection: "Connection",
};
