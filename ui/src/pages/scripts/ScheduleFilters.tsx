import { useMemo } from "react";
import type { ScheduleFireRow, ScheduleTimeline } from "@/api/portal/hooks/scheduleTimeline";
import type { ProjectListing } from "@/components/projects/ProjectListing";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { ProjectFilter } from "@/components/projects/ProjectFilter";
import type { ProjectParam } from "@/components/projects/projectParam";
import { facetOptions } from "./facetOptions";

/** ScheduleFacets are the filters the tab narrows its rows by (#1992): the
 * Automations list's author, category and tag. "" is no filter. */
export interface ScheduleFacets {
  owner: string;
  category: string;
  tag: string;
}

export const NO_FACETS: ScheduleFacets = { owner: "", category: "", tag: "" };

// matchesFacets reports whether a row passes every chosen filter.
export function matchesFacets(row: ScheduleFireRow, f: ScheduleFacets): boolean {
  return (
    (!f.owner || row.owner_email === f.owner) &&
    (!f.category || row.category === f.category) &&
    (!f.tag || row.tags.includes(f.tag))
  );
}

// ScheduleFilterBar is the Automations list's author, category, tag and
// Project filters over the schedules on this tab (#3000 adds Project). The options are read from every
// row, not the filtered ones, so choosing one value never removes the others,
// and each script is counted once however many sections it appears in.
export function ScheduleFilterBar({
  rows,
  facets,
  onFacets,
  project,
  onProject,
}: {
  rows: ScheduleFireRow[];
  facets: ScheduleFacets;
  onFacets: (facets: ScheduleFacets) => void;
  project?: ProjectParam;
  onProject?: (project: ProjectParam) => void;
}) {
  const options = useMemo(() => {
    const scripts = [...new Map(rows.map((r) => [r.script_id, r])).values()];
    return {
      owner: facetOptions(scripts, (r) => (r.owner_email ? [r.owner_email] : []), "All authors"),
      category: facetOptions(scripts, (r) => (r.category ? [r.category] : []), "All categories"),
      tag: facetOptions(scripts, (r) => r.tags, "All tags"),
    };
  }, [rows]);
  const set = (patch: Partial<ScheduleFacets>) => onFacets({ ...facets, ...patch });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <FilterSelect
        label="Filter by author"
        value={facets.owner}
        onChange={(owner) => set({ owner })}
        options={options.owner}
      />
      <FilterSelect
        label="Filter by category"
        value={facets.category}
        onChange={(category) => set({ category })}
        options={options.category}
      />
      <FilterSelect
        label="Filter by tag"
        value={facets.tag}
        onChange={(tag) => set({ tag })}
        options={options.tag}
      />
      {project && onProject && <ProjectFilter kind="automation" value={project} onChange={onProject} />}
    </div>
  );
}

/**
 * projectLine says how many of the automations the other filters leave are
 * in the project chosen (#3000): "3 of 9 scheduled automations are in Acme
 * website or its sub-projects." Empty when no project is chosen.
 */
export function projectLine(p: ProjectParam, name: string, shown: number, of: number): string {
  if (!p.project) return "";
  const noun = of === 1 ? "scheduled automation" : "scheduled automations";
  const verb = shown === 1 && of === 1 ? "is" : "are";
  if (p.project === "none") return `${shown} of ${of} ${noun} ${verb} in no project.`;
  return `${shown} of ${of} ${noun} ${verb} in ${name}${p.sub ? " or its sub-projects" : ""}.`;
}

/** scriptIDs is every scheduled script on the timeline, once each. */
export function scriptIDs(data: ScheduleTimeline | undefined): string[] {
  return [...new Set((data?.sections ?? []).flatMap((s) => s.rows.map((r) => r.script_id)))];
}

/**
 * narrow is each section's rows the filters leave, and the line saying how
 * many of the automations the other filters leave are in the project chosen
 * (#3000).
 */
export function narrow<S extends { rows: ScheduleFireRow[] }>(drawn: S[], facets: ScheduleFacets, projects: ProjectListing) {
  const faceted = drawn.flatMap((s) => s.rows).filter((row) => matchesFacets(row, facets));
  const shown = drawn.map((section) => ({
    ...section,
    rows: section.rows.filter((row) => matchesFacets(row, facets) && projects.shows(row.script_id)),
  }));
  const count = (rows: ScheduleFireRow[]) => new Set(rows.map((r) => r.script_id)).size;
  const line = projectLine(projects.param, projects.name, count(shown.flatMap((s) => s.rows)), count(faceted));
  return { shown, line };
}
