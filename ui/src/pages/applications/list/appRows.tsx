import { CircleAlert, FolderPlus, ListTree, RotateCw, ScrollText, TriangleAlert, type LucideIcon } from "lucide-react";

import type { AppNote, AppRow, NoteKind, useApplicationList } from "@/api/applications/list";
import { plainName } from "@/components/attributes/attributeList";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { compareNames } from "@/lib/sortByName";
import { plural, sayWhen } from "@/lib/values";
import { NOTE_FILTER, pageOf, sayNote, sayRelease, type Navigate } from "../words";
import { sayRead, StatusCell } from "./StatusCell";

// The columns, rows and filters of the list of applications (#3366).

/** An application, and the project it stands under where the list is in groups. */
export interface Shown {
  app: AppRow;
  under?: { id: string; name: string; note: React.ReactNode };
}

const sayProjects = ({ projects }: AppRow) => (projects?.length ? projects.map((p) => p.name).join(", ") : "None");

export const columnsOf = (doing: RowDoing): ListColumn<Shown>[] => [
  { id: "status", label: "Status", text: ({ app }) => (app.notes ?? []).map(sayNote)[0] ?? "", cell: ({ app }) => <StatusCell app={app} wayOf={wayOf(app, doing)} />, width: 210, order: "text" },
  { id: "owner", label: "Owner", text: ({ app }) => doing.nameOf(app.owner_email), width: 130, order: "text" },
  { id: "release", label: "Release", text: ({ app }) => sayRelease(app.current_release), width: 110, order: "amount" },
  { id: "updated", label: "Updated", text: ({ app }) => sayWhen(new Date(app.updated_at)), cell: ({ app }) => <When at={app.updated_at} />, width: 112, order: "time" },
  { id: "projects", label: "Projects", text: ({ app }) => sayProjects(app), width: 140 },
  { id: "description", label: "Description", text: ({ app }) => app.description || "None", width: 240, hidden: true },
];

/** Where each thing to know about an application is put right. */
const OPENS: Partial<Record<NoteKind, { label: (n: AppNote) => string; icon: LucideIcon; to: (app: string) => string }>> = {
  problems: { label: () => "Open the problems", icon: CircleAlert, to: (app) => pageOf(app) },
  blocked: { label: () => "Open the problems", icon: TriangleAlert, to: (app) => pageOf(app) },
  unreleased: { label: () => "Open the unreleased parts", icon: ListTree, to: (app) => pageOf(app, "parts", "?changed=yes") },
  failed_migration: { label: () => "Open the failed migration", icon: CircleAlert, to: (app) => pageOf(app, "overview") },
  migrations: { label: ({ environment }) => `Open the migrations waiting in ${environment}`, icon: ScrollText, to: (app) => pageOf(app, "releases") },
};

export interface RowDoing {
  go: Navigate;
  nameOf: (email: string) => string;
  onAgain: () => void;
  addToProject: (app: AppRow) => void;
  /** The star of one, by its name. */
  stars: (name: string) => Pick<ListRow, "starred" | "onStar">;
}

/** Where one thing to know about an application is put right. */
const wayOf = (app: AppRow, { go, onAgain }: RowDoing) => (note: AppNote): Action | undefined => {
  if (note.kind === "unknown") return { id: "again", label: "Load the status again", icon: RotateCw, onSelect: onAgain };
  const way = OPENS[note.kind];
  return way && { id: `${note.kind}${note.environment ?? ""}`, label: way.label(note), icon: way.icon, onSelect: () => go(way.to(app.id)) };
};

const opening = (app: AppRow, doing: RowDoing): Action[] => (app.notes ?? []).flatMap((note) => wayOf(app, doing)(note) ?? []);

export function rowOf({ app, under }: Shown, doing: RowDoing): ListRow {
  const [first, ...others] = app.notes ?? [];
  return {
    id: under ? `${app.id}~${under.id}` : app.id,
    name: app.name,
    href: inBase(pageOf(app.id)),
    onOpen: () => doing.go(pageOf(app.id)),
    ...doing.stars(app.name),
    under: app.description,
    line: [first && `${sayNote(first)}${others.length ? ` and ${others.length} more` : ""}`, sayRelease(app.current_release), doing.nameOf(app.owner_email), sayRead(app)].filter(Boolean),
    actions: [opening(app, doing), [{ id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => doing.addToProject(app) }]],
    group: under && { id: under.id, title: under.name, note: under.note },
  };
}

type List = Pick<ReturnType<typeof useApplicationList>, "choices" | "rows" | "query">;
const ORDER = Object.keys(NOTE_FILTER);
const NO_PROJECT = "Not in a project";

/** Attributes the rows hold can narrow the list too. */
function attributeFilters({ choices, rows, query }: List): ListFilter[] {
  const labels = new Map(rows.flatMap((r) => (r.attributes ?? []).map((a) => [a.filter, a.label] as const)));
  return Object.keys(query.data?.filters ?? {}).filter((id) => id.startsWith("attr.")).map((id) => ({ id, label: labels.get(id) ?? plainName(id), options: choices(id) }));
}

export const filtersOf = (list: List): ListFilter[] => [
  { id: "status", label: "Status", options: list.choices("status", (v) => NOTE_FILTER[v]).sort((a, b) => ORDER.indexOf(a.value) - ORDER.indexOf(b.value)) },
  { id: "owner", label: "Owner", options: list.choices("owner") },
  { id: "project", label: "Project", options: list.choices("project", (v) => (v === "none" ? NO_PROJECT : undefined)) },
  { id: "schema", label: "Database", options: list.choices("schema", (v) => (v === "yes" ? "With a database" : "Without a database")) },
  { id: "updated", label: "Updated", kind: "days", options: list.choices("updated") },
  { id: "attention", label: "Needs attention", kind: "only", elsewhere: true, options: list.choices("attention", (v) => (v === "yes" ? "Needs attention" : "No action needed")) },
  ...attributeFilters(list),
];

const FIRST = 10;

/** One row for each project an application is in, project after project, and those in none at the end. */
export function inGroups(rows: AppRow[], whole: ReadonlySet<string>, more: (id: string, name: string, count: number, all: boolean) => React.ReactNode): Shown[] {
  const groups = new Map<string, { name: string; apps: AppRow[] }>();
  for (const app of rows) {
    for (const { id, name } of app.projects?.length ? app.projects : [{ id: "none", name: NO_PROJECT }]) {
      const group = groups.get(id) ?? { name, apps: [] };
      group.apps.push(app);
      groups.set(id, group);
    }
  }
  return [...groups]
    .sort(([a, x], [b, y]) => Number(a === "none") - Number(b === "none") || compareNames(x.name, y.name))
    .flatMap(([id, { name, apps }]) => {
      const all = whole.has(id);
      const note = apps.length > FIRST ? more(id, name, apps.length, all) : plural(apps.length, "application");
      return apps.slice(0, all ? undefined : FIRST).map((app) => ({ app, under: { id, name, note } }));
    });
}
