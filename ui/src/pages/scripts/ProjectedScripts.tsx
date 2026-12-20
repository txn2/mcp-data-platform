import { ListedAttributes } from "@/components/attributes/ListedAttributes";
import { GroupHeading, groupByProject, type ProjectListing } from "@/components/projects/ProjectListing";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import { RowProjectsContext } from "@/components/projects/RowProjects";
import { ScriptsSection } from "./ScriptsSection";

/** ProjectedScripts is the listing as projects and attributes shape it (#2990, #3157): a project's automations, those an attribute filter finds, those in no project, or every row, grouped by project or not. */
export function ProjectedScripts({
  projects,
  grouped,
  rows,
  ...section
}: { projects: ProjectListing; grouped: boolean } & Parameters<typeof ScriptsSection>[0]) {
  if (projects.scoped) return <ProjectScopedList kind="automation" listing={projects} noun="automations" onNavigate={section.onNavigate} />;
  const kept = rows.filter((r) => projects.keep(r.script.id));
  const groups = grouped ? groupByProject(kept, (r) => r.script.id, projects.tags) : [{ id: "-", title: "", rows: kept }];
  return (
    <ListedAttributes kind="automation" ids={kept.map((r) => r.script.id)} onNavigate={section.onNavigate}>
      {groups.map((g) => (
        <RowProjectsContext.Provider key={g.id} value={{ kind: "automation", tags: projects.tags, onNavigate: section.onNavigate, offerAdd: grouped && g.id === "" }}>
          <div className="space-y-1">
            {grouped && <GroupHeading group={g} onNavigate={section.onNavigate} />}
            <ScriptsSection rows={g.rows} {...section} />
          </div>
        </RowProjectsContext.Provider>
      ))}
    </ListedAttributes>
  );
}

