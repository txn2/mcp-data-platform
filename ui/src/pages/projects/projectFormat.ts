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
  { title: "Resources", kinds: ["resource"], noun: "resource" },
  { title: "Resource folders", kinds: ["resource_folder"], noun: "resource folder" },
  { title: "Webhook sources", kinds: ["webhook_source"], noun: "webhook source" },
  { title: "Tables", kinds: ["dataset"], noun: "table" },
  { title: "Connections", kinds: ["connection"], noun: "connection" },
  { title: "Prompts", kinds: ["prompt"], noun: "prompt" },
];

/**
 * listOf is where a section's list is filtered to a project (#2990): the
 * portal's own list of that kind, or the project's folder in Resources.
 */
export function listOf(kind: ProjectKind, project: string): { label: string; path: string } | undefined {
  const q = `?project=${encodeURIComponent(project)}`;
  const lists: Partial<Record<ProjectKind, { label: string; path: string }>> = {
    site: { label: "Sites", path: `/sites${q}` },
    application: { label: "Applications", path: `/applications${q}` },
    automation: { label: "Automations", path: `/automations${q}` },
    asset: { label: "Assets", path: `/assets${q}` },
    collection: { label: "Collections", path: `/collections${q}` },
    knowledge_page: { label: "Knowledge", path: `/knowledge/pages${q}` },
    prompt: { label: "Prompts", path: `/prompts${q}` },
    secret: { label: "Secrets", path: `/admin/secrets${q}` },
    resource: { label: "Resources", path: `/resources/lib/${encodeURIComponent(`project:${project}`)}` },
  };
  return lists[kind];
}

export const KIND_LABEL: Record<ProjectKind, string> = {
  site: "Site",
  application: "Application",
  automation: "Automation",
  asset: "Asset",
  collection: "Collection",
  resource: "Resource",
  knowledge_page: "Knowledge page",
  resource_folder: "Resource folder",
  prompt: "Prompt",
  connection: "Connection",
  webhook_source: "Webhook source",
  dataset: "Table",
  secret: "Secret",
};
