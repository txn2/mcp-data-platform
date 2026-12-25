import { BookOpen, Boxes, FileText, FolderClosed, Globe, KeyRound, LayoutGrid, MessageSquare, Plug, Table, Webhook, Zap, type LucideIcon } from "lucide-react";

import type { ItemKind, ListedItem } from "@/api/portal/hooks/projectItems";
import type { ProjectKind } from "@/api/portal/hooks/projects";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { readCron } from "@/lib/scheduleCron";
import { capital, cronWords } from "@/lib/scheduleWords";
import { plural } from "@/lib/values";
import { kindLabel } from "@/pages/connections/words";

// What the things of a project are called, and what is said about each.

export interface Group {
  id: string;
  label: string;
  kinds: ItemKind[];
}

/** The headings of the list, in their order. */
export const GROUPS: Group[] = [
  { id: "site", label: "Sites", kinds: ["site"] },
  { id: "application", label: "Applications", kinds: ["application"] },
  { id: "automation", label: "Automations", kinds: ["automation"] },
  { id: "asset", label: "Assets and collections", kinds: ["asset", "collection"] },
  { id: "knowledge_page", label: "Knowledge pages", kinds: ["knowledge_page"] },
  { id: "resource", label: "Resources", kinds: ["resource", "resource_folder"] },
  { id: "webhook_source", label: "Webhook sources", kinds: ["webhook_source"] },
  { id: "dataset", label: "Tables", kinds: ["dataset"] },
  { id: "connection", label: "Connections", kinds: ["connection"] },
  { id: "prompt", label: "Prompts", kinds: ["prompt"] },
];

export const KINDS: Record<ProjectKind, { icon: LucideIcon; one: string; many: string }> = {
  site: { icon: Globe, one: "Site", many: "Sites" },
  application: { icon: Boxes, one: "Application", many: "Applications" },
  automation: { icon: Zap, one: "Automation", many: "Automations" },
  asset: { icon: LayoutGrid, one: "Asset", many: "Assets" },
  collection: { icon: LayoutGrid, one: "Collection", many: "Collections" },
  knowledge_page: { icon: BookOpen, one: "Knowledge page", many: "Knowledge pages" },
  resource: { icon: FileText, one: "File", many: "Resources" },
  resource_folder: { icon: FolderClosed, one: "Folder", many: "Folders of Resources" },
  webhook_source: { icon: Webhook, one: "Webhook source", many: "Webhook sources" },
  dataset: { icon: Table, one: "Table", many: "Tables" },
  connection: { icon: Plug, one: "Connection", many: "Connections" },
  prompt: { icon: MessageSquare, one: "Prompt", many: "Prompts" },
  secret: { icon: KeyRound, one: "Secret", many: "Secrets" },
};

type Facts = ListedItem["facts"];
const text = (f: Facts, name: string) => (typeof f[name] === "string" ? (f[name] as string) : "");
const count = (f: Facts, name: string) => (typeof f[name] === "number" ? (f[name] as number) : Number(f[name] ?? 0) || 0);
const texts = (f: Facts, name: string) => (Array.isArray(f[name]) ? (f[name] as unknown[]).map(String) : []);

const and = (names: string[]) => (names.length < 2 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`);

function sayRuns(f: Facts): string {
  const cron = readCron(text(f, "cron_spec"));
  return text(f, "cron_spec") && !("error" in cron) ? capital(cronWords(cron)) : text(f, "description");
}

const WEBHOOK: Record<string, string> = { waiting: "Waiting for its first event", disabled: "Turned off" };

function sayEvents(f: Facts): string {
  const today = count(f, "events_last_day");
  if (WEBHOOK[text(f, "status")]) return WEBHOOK[text(f, "status")]!;
  return today ? `${plural(today, "event")} in 24 hours` : "No event in 24 hours";
}

const SAY: Record<ItemKind, (f: Facts, name: string) => (string | false)[]> = {
  site: (f) => [capital(and(texts(f, "environment_names")))],
  application: (f) => [count(f, "release") > 0 ? `Release ${count(f, "release")}` : "Not released yet"],
  automation: (f) => [sayRuns(f)],
  asset: (f, name) => [fileKindName({ contentType: text(f, "type"), fileName: name }), count(f, "version") > 1 && `version ${count(f, "version")}`],
  collection: (f) => [f.items === undefined ? "Collection" : `Collection of ${count(f, "items")}`],
  knowledge_page: (f) => [text(f, "description")],
  resource: (f, name) => [fileKindName({ contentType: text(f, "type"), fileName: name }), count(f, "size_bytes") > 0 && formatBytes(count(f, "size_bytes"))],
  resource_folder: (f) => [f.files === undefined ? "Folder" : `Folder of ${count(f, "files")}`],
  webhook_source: (f) => [sayEvents(f)],
  dataset: (f) => [text(f, "connection"), text(f, "description")],
  connection: (f) => [text(f, "kind") && kindLabel(text(f, "kind")), text(f, "description")],
  prompt: (f) => [text(f, "description")],
};

/** What is known about a thing, in a line. */
export const sayFacts = (i: ListedItem): string => SAY[i.kind](i.facts, i.name).filter(Boolean).join(", ");

export const isFailing = (i: ListedItem): boolean => i.facts.failing === true || i.facts.status === "failing";

/** Who keeps it, or changed it last. */
export const personOf = (i: ListedItem): string => text(i.facts, "owner") || text(i.facts, "updated_by") || (texts(i.facts, "owners")[0] ?? "");
export const changedAt = (i: ListedItem): string => text(i.facts, "updated_at") || text(i.facts, "last_event_at");

export interface TeamAccess {
  level: "view" | "manage";
  environments: string[] | null;
}

/** What everyone on the team can do with a site through the project. */
export const teamAccess = (i: ListedItem, project: string): TeamAccess | undefined => (i.facts.team_access as Record<string, TeamAccess> | undefined)?.[project];
