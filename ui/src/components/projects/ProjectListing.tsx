import { useCallback, useState } from "react";
import { useAttributeMatches, type AttributeKind, type AttributeReason } from "@/api/portal/hooks/attributes";
import { useItemsProjects, useProjectKindItems, useProjects, type ProjectRef } from "@/api/portal/hooks/projects";
import { AttributeChips, FilterRefused } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { useAttributeParam } from "@/components/attributes/attributeTerms";
import { compareNames } from "@/lib/sortByName";
import { ProjectFilter } from "./ProjectFilter";
import { useProjectParam, type ProjectParam } from "./projectParam";

/** The kinds whose lists are filtered by project: every kind that holds attributes, but projects themselves. */
export type ListedKind = Exclude<AttributeKind, "project">;

export interface ProjectListing {
  param: ProjectParam;
  setParam: (p: ProjectParam) => void;
  /** The attribute filters, as the address carries them (#3157). */
  terms: string[];
  setTerms: (terms: string[]) => void;
  /** Reads both filters from the address again, for a page that stays mounted while the portal moves. */
  reread: () => void;
  /** Why each item matches the attribute filters, by id. */
  matches: Record<string, AttributeReason[]>;
  /** The server refused a filter. */
  refused: Error | null;
  /** Each listed item's projects, by id. */
  tags: Record<string, ProjectRef[]>;
  /** A project or an attribute filter is chosen: the page shows ProjectScopedList in place of its own list. */
  scoped: boolean;
  /** keep reports whether a row stays listed under In no project. */
  keep: (id: string) => boolean;
  /**
   * shows reports whether a row stays listed under the filters chosen: linked
   * to the project (or a sub-projects unless left out), in no project, and
   * matching every attribute filter (#3000, #3157). For a list that narrows
   * its own rows rather than showing ProjectScopedList in their place.
   */
  shows: (id: string) => boolean;
  /** The chosen project's name, "this project" until it is known. */
  name: string;
}

// useProjectListing is what a list page needs for projects (#2990) and for
// attributes (#3157): both filters in the address, the tags of the rows it
// lists, and whether a row matches.
export function useProjectListing(kind: ListedKind, ids: string[]): ProjectListing {
  const [param, setParam, rereadParam] = useProjectParam();
  const [terms, setTerms, rereadTerms] = useAttributeParam();
  const reread = useCallback(() => {
    rereadParam();
    rereadTerms();
  }, [rereadParam, rereadTerms]);
  const { data: matches = NO_MATCHES, error: refused } = useAttributeMatches(kind, terms);
  const { data: tags = NO_TAGS } = useItemsProjects(kind, ids);
  const none = param.project === "none";
  const inOne = !!param.project && !none;
  const linked = useProjectKindItems(inOne ? param.project : "", kind, param.sub).data;
  const inProject = new Set(linked?.map((it) => it.id));
  const name = useProjectName(param.project);
  const keep = (id: string) => !none || tags[id]?.length === 0;
  return {
    param,
    setParam,
    terms,
    setTerms,
    reread,
    matches,
    refused,
    tags,
    scoped: inOne || terms.length > 0,
    keep,
    shows: (id) => (inOne ? inProject.has(id) : keep(id)) && (terms.length === 0 || matches[id] !== undefined),
    name,
  };
}

const NO_MATCHES: Record<string, AttributeReason[]> = {};
const NO_TAGS: Record<string, ProjectRef[]> = {};

/** useProjectName is a project's name, "this project" until it is known. */
function useProjectName(id: string): string {
  return useProjects("active").data?.projects?.find((p) => p.id === id)?.name ?? "this project";
}

/** ListFilters is the Project and Attributes filters every kind's list carries. */
export function ListFilters({ kind, listing }: { kind: ListedKind; listing: Pick<ProjectListing, "param" | "setParam" | "terms" | "setTerms"> }) {
  return (
    <>
      <ProjectFilter kind={kind} value={listing.param} onChange={listing.setParam} />
      <AttributeFilter kind={kind} terms={listing.terms} onChange={listing.setTerms} />
    </>
  );
}

/** ListFilterChips is a list's attribute filters, and what the server says of one it refused. */
export function ListFilterChips({ kind, listing, nouns }: { kind: ListedKind; listing: ProjectListing; nouns: string }) {
  return (
    <>
      <AttributeChips kind={kind} terms={listing.terms} matches={listing.matches} onChange={listing.setTerms} />
      {listing.refused && <FilterRefused error={listing.refused} nouns={nouns} />}
    </>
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
