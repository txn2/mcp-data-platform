import { useState } from "react";
import { useItemsProjects, useProjectKindItems, useProjects, type ProjectKind, type ProjectRef } from "@/api/portal/hooks/projects";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { ProjectFilter } from "./ProjectFilter";
import { useProjectParam, type ProjectParam } from "./projectParam";

/** inApp is a portal address as the shell navigates to it. */
function inApp(path: string | undefined): string {
  if (!path) return "";
  return path.startsWith("/portal/") ? path.slice("/portal".length) : path;
}

export interface ProjectListing {
  param: ProjectParam;
  setParam: (p: ProjectParam) => void;
  /** Each listed item's projects, by id. */
  tags: Record<string, ProjectRef[]>;
  /** A project is chosen: the page shows ProjectScopedList in place of its own list. */
  scoped: boolean;
  /** keep reports whether a row stays listed under In no project. */
  keep: (id: string) => boolean;
  /**
   * shows reports whether a row stays listed under the filter chosen: linked
   * to the project (or a sub-projects unless left out), in no project, or any
   * row when none is chosen (#3000). For a list that narrows its own rows
   * rather than showing ProjectScopedList in their place.
   */
  shows: (id: string) => boolean;
  /** The chosen project's name, "this project" until it is known. */
  name: string;
}

// useProjectListing is what a list page needs for projects (#2990): the
// filter in the address, the tags of the rows it lists, and whether a row is
// in no project.
export function useProjectListing(kind: ProjectKind, ids: string[]): ProjectListing {
  const [param, setParam] = useProjectParam();
  const tags = useItemsProjects(kind, ids).data ?? {};
  const none = param.project === "none";
  const scoped = !!param.project && !none;
  const linked = useProjectKindItems(scoped ? param.project : "", kind, param.sub).data;
  const inProject = new Set((linked ?? []).map((it) => it.id));
  const name = useProjects("active").data?.projects?.find((p) => p.id === param.project)?.name ?? "this project";
  const keep = (id: string) => !none || (tags[id] !== undefined && tags[id]!.length === 0);
  return {
    param,
    setParam,
    tags,
    scoped,
    keep,
    shows: (id) => (scoped ? inProject.has(id) : keep(id)),
    name,
  };
}

export { ProjectFilter };

// ProjectScopedList is a list page filtered to a project (#2990): the items of
// the page's kind linked to the project, and to its sub-projects unless left
// out, that the reader can open, each with the project it is in. A line names
// the project and links back to it.
export function ProjectScopedList({
  kind,
  param,
  noun,
  onNavigate,
  own,
}: {
  kind: ProjectKind;
  param: ProjectParam;
  noun: string;
  onNavigate: (path: string) => void;
  /** What the project holds of its own of this kind, listed first: its pages, its Resources folder. */
  own?: React.ReactNode;
}) {
  const { data = [], isLoading } = useProjectKindItems(param.project, kind, param.sub);
  const name = useProjects("active").data?.projects?.find((p) => p.id === param.project)?.name ?? "this project";
  const rows = [...data].sort((a, b) => compareNames(a.name, b.name));
  return (
    <div className="space-y-2">
      {own}
      <p className="text-sm text-muted-foreground">
        {rows.length} {noun} linked to{" "}
        <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(param.project)}`)}>
          {name}
        </button>
        {param.sub ? " and its sub-projects" : ""}.
      </p>
      <div className="overflow-hidden rounded-xl border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Project</TableHead>
              <TableHead>Owner</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((it) => (
              <TableRow key={it.id}>
                <TableCell className="whitespace-normal">
                  {it.path ? (
                    <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(inApp(it.path))}>
                      {it.name}
                    </button>
                  ) : (
                    <span className="font-medium">{it.name}</span>
                  )}
                  {typeof it.facts.description === "string" && it.facts.description && <div className="line-clamp-1 text-xs text-muted-foreground">{it.facts.description}</div>}
                </TableCell>
                <TableCell>
                  <button type="button" className="hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(it.project)}`)}>
                    {it.project_name}
                  </button>
                </TableCell>
                <TableCell>{String(it.facts.owner ?? "") || "—"}</TableCell>
              </TableRow>
            ))}
            {!isLoading && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={3} className="py-6 text-center text-sm text-muted-foreground">
                  No {noun} you can open are in {name}.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

/** useGroupByProject is whether a list is grouped by project, remembered in this browser per list (#2990). */
export function useGroupByProject(list: string): [boolean, (on: boolean) => void] {
  const storageKey = `portal.group-by-project.${list}`;
  const [on, setOn] = useState(() => typeof window !== "undefined" && window.localStorage.getItem(storageKey) === "1");
  const set = (v: boolean) => {
    setOn(v);
    window.localStorage.setItem(storageKey, v ? "1" : "0");
  };
  return [on, set];
}

export interface ProjectGroup<T> {
  /** The project's id; "" for In no project. */
  id: string;
  title: string;
  rows: T[];
}

/** groupByProject sorts rows into one section per project, a row in several listed in each, then In no project. */
export function groupByProject<T>(rows: T[], idOf: (row: T) => string, tags: Record<string, ProjectRef[]>): ProjectGroup<T>[] {
  const groups = new Map<string, ProjectGroup<T>>();
  const none: T[] = [];
  for (const row of rows) {
    const refs = tags[idOf(row)] ?? [];
    if (refs.length === 0) none.push(row);
    for (const r of refs) {
      const g = groups.get(r.id!) ?? { id: r.id!, title: r.name, rows: [] };
      g.rows.push(row);
      groups.set(r.id!, g);
    }
  }
  const out = [...groups.values()].sort((a, b) => compareNames(a.title, b.title));
  if (none.length > 0) out.push({ id: "", title: "In no project", rows: none });
  return out;
}

/** GroupToggle is the Group by project control. */
export function GroupToggle({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-center gap-1.5 text-sm text-muted-foreground">
      <input type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked)} />
      Group by project
    </label>
  );
}

/** GroupHeading heads one project's section, opening the project. */
export function GroupHeading({ group, onNavigate }: { group: ProjectGroup<unknown>; onNavigate: (path: string) => void }) {
  return (
    <h3 className="mt-2 text-sm font-semibold">
      {group.id ? (
        <button type="button" className="hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(group.id)}`)}>
          {group.title}
        </button>
      ) : (
        group.title
      )}{" "}
      <span className="text-xs font-normal text-muted-foreground">{group.rows.length}</span>
    </h3>
  );
}
