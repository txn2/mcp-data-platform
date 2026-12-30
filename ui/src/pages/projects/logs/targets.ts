import { useMemo, useRef } from "react";
import { FolderKanban, Layers, SquareCheck } from "lucide-react";

import { apiFetch } from "@/api/portal/client";
import type { Log, LogEntry, LogTarget } from "@/api/portal/hooks/logs";
import { findProjects } from "@/api/portal/hooks/projectList";
import type { Epic, WorkItem } from "@/api/portal/hooks/work";
import type { Found, PickItem, PickSource } from "@/lib/picker";
import { finds } from "@/lib/picker";
import { mayDo } from "../words";
import { isLogged } from "@/components/logs/logWords";

// What an entry is recorded on, as the form looks for it: work items, epics
// and projects where the reader may record.

export interface Target {
  kind: LogTarget;
  id: string;
  title: string;
  reference?: string;
  project: { id: string; name: string };
}

export const targetKey = (t: Pick<Target, "kind" | "id">) => `${t.kind}:${t.id}`;

export const ofItem = (x: WorkItem): Target => ({ kind: "work_item", id: x.id, title: x.title, reference: x.reference, project: { id: x.project, name: x.project_name } });
export const ofEpic = (e: Epic): Target => ({ kind: "epic", id: e.id, title: e.title, reference: e.reference, project: { id: e.project, name: e.project_name } });
export const ofProject = (p: { id: string; name: string }): Target => ({ kind: "project", id: p.id, title: p.name, project: { id: p.id, name: p.name } });
export const ofEntry = ({ on }: LogEntry): Target => on;

const LOOKS = { work_item: { icon: SquareCheck, group: "Work items" }, epic: { icon: Layers, group: "Epics" }, project: { icon: FolderKanban, group: "Projects" } };

/** WEB-26 Confirmation text opens the booking */
export const targetName = (t: Target) => (t.kind === "project" || !t.reference ? t.title : `${t.reference} ${t.title}`);

export const targetItem = (t: Target): PickItem => ({ id: targetKey(t), name: targetName(t), detail: t.kind === "project" ? undefined : t.project.name, ...LOOKS[t.kind] });

interface FoundWork {
  items: WorkItem[];
  total: number;
  projects?: Record<string, { can_write: boolean }>;
}

const MOST = "30";
const workFor = (text: string, project: string, signal: AbortSignal) =>
  apiFetch<FoundWork>(`${project ? `/projects/${encodeURIComponent(project)}` : ""}/work/list?${new URLSearchParams({ per_page: MOST, ...(text && { q: text }) })}`, { signal });

const epicsOf = (project: string, signal: AbortSignal) => apiFetch<{ epics: Epic[] }>(`/projects/${encodeURIComponent(project)}/epics`, { signal }).then((r) => r.epics.filter((e) => e.status !== "archived"));

/** Without a project there is no list of every epic: the ones of the items that were found. */
const epicsIn = (items: WorkItem[]): Target[] => {
  const by = new Map(items.filter((x) => x.epic).map((x) => [x.epic, x]));
  return [...by.values()].map((x) => ({ kind: "epic", id: x.epic, title: x.epic_title, reference: x.epic_reference, project: { id: x.project, name: x.project_name } }));
};

async function lookFor(text: string, project: string, signal: AbortSignal): Promise<Target[]> {
  const [work, projects, epics] = await Promise.all([workFor(text, project, signal), findProjects(text, signal), project ? epicsOf(project, signal) : undefined]);
  const items = work.items.filter((x) => work.projects?.[x.project]?.can_write !== false);
  const fits = (t: Target) => finds(targetItem(t), text);
  const own = projects.items.filter((p) => mayDo(p.role).write && (!project || p.id === project)).map(ofProject);
  return [...items.map(ofItem), ...(epics ? epics.map(ofEpic).filter(fits) : epicsIn(items)), ...own];
}

/** Looks in one project, or in all of them. `find` gives what was found by its key. */
export function useTargets(logs: Log[], project = "") {
  const seen = useRef(new Map<string, Target>());
  const source = useMemo<PickSource>(() => ({
    word: ["item", "items"],
    placeholder: "Search by number or title",
    grouped: true,
    whenEmpty: "Nothing here can have entries.",
    search: async (text, signal): Promise<Found> => {
      const all = (await lookFor(text, project, signal)).filter((t) => logs.some((l) => isLogged(l, t.kind, t.project.id)));
      for (const t of all) seen.current.set(targetKey(t), t);
      return { items: all.map(targetItem) };
    },
  }), [logs, project]);
  return { source, find: (key: string) => seen.current.get(key) };
}
