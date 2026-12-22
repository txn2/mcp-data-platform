import { useProject, type ProjectView } from "@/api/portal/hooks/projects";
import { usePlaceName } from "@/lib/goBack";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { ProjectDetails } from "./ProjectDetails";
import { ProjectKnowledge } from "./ProjectKnowledge";
import { ProjectOverview } from "./ProjectOverview";
import { ProjectResources } from "./ProjectResources";
import { ProjectTeam, who } from "./ProjectTeam";
import { ProjectTimeline } from "./timeline/ProjectTimeline";
import { ProjectWork } from "./work/ProjectWork";
import { ROLE_LABEL } from "./projectFormat";

export type ProjectTab = "overview" | "work" | "timeline" | "knowledge" | "resources" | "team" | "details";

/** readProjectPath reads a project page address: its id, tab and open page. */
export function readProjectPath(path: string): { id: string; tab: ProjectTab; page: string } {
  const [, , rawId = "", rawTab = "", rawPage = ""] = path.split("?")[0]!.split("/");
  const tabs: ProjectTab[] = ["work", "timeline", "knowledge", "resources", "team", "details"];
  const tab = (tabs as string[]).includes(rawTab) ? (rawTab as ProjectTab) : "overview";
  return { id: decodeURIComponent(rawId), tab, page: tab === "knowledge" || tab === "work" ? decodeURIComponent(rawPage) : "" };
}

// ProjectPage is one project (#2892): Overview (the brief and the linked
// work), Work (its epics and work items, #3260), Timeline (what happened and when, #3159), Knowledge (its pages), Resources (its folder), Team and Details.
// The server answers 404 to anyone not on its team, so no other page tells
// whether a project exists.
export function ProjectPage({ path, location = path, onNavigate }: { path: string; location?: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const { id, tab, page } = readProjectPath(path);
  const { data: view, error, isLoading } = useProject(id);
  // The page opened from here says "Back to <project>" (#2992).
  usePlaceName(view?.name);
  const base = `/projects/${encodeURIComponent(id)}`;

  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    );
  }
  if (isLoading || !view) return <p className="text-sm text-muted-foreground">Loading…</p>;

  const tabs: { key: ProjectTab; label: string; count?: number }[] = [
    { key: "overview", label: "Overview" },
    { key: "work", label: "Work" },
    { key: "timeline", label: "Timeline" },
    { key: "knowledge", label: "Knowledge" },
    { key: "resources", label: "Resources" },
    { key: "team", label: "Team", count: view.team.own.length + view.team.inherited.length },
    { key: "details", label: "Details" },
  ];

  return (
    <div className="space-y-4">
      <ProjectHeader view={view} onNavigate={onNavigate} />
      <div role="tablist" aria-label="Project" className="flex gap-1 overflow-x-auto border-b">
        {tabs.map((t) => (
          <button
            key={t.key}
            type="button"
            role="tab"
            aria-selected={tab === t.key}
            className={`-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm ${tab === t.key ? "border-foreground font-medium text-foreground" : "border-transparent text-muted-foreground hover:text-foreground"}`}
            onClick={() => onNavigate(t.key === "overview" ? base : `${base}/${t.key}`)}
          >
            {t.label}
            {t.count !== undefined && <span className="ml-1.5 rounded-full bg-muted px-1.5 text-xs">{t.count}</span>}
          </button>
        ))}
      </div>
      <div role="tabpanel" aria-label={tabs.find((t) => t.key === tab)!.label}>
        <TabPanel tab={tab} view={view} page={page} location={location} onNavigate={onNavigate} />
      </div>
    </div>
  );
}

function TabPanel({
  tab,
  view,
  page,
  location,
  onNavigate,
}: {
  tab: ProjectTab;
  view: ProjectView;
  page: string;
  location: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}) {
  switch (tab) {
    case "work":
      return <ProjectWork view={view} page={page} location={location} onNavigate={onNavigate} />;
    case "timeline":
      return <ProjectTimeline view={view} location={location} onNavigate={onNavigate} />;
    case "knowledge":
      return <ProjectKnowledge view={view} page={page} location={location} editing={location.split("?")[0]!.endsWith("/edit")} onNavigate={onNavigate} />;
    case "resources":
      return <ProjectResources view={view} location={location} onNavigate={onNavigate} />;
    case "team":
      return <ProjectTeam view={view} />;
    case "details":
      return <ProjectDetails key={view.id} view={view} onNavigate={onNavigate} />;
    default:
      return <ProjectOverview view={view} location={location} onNavigate={onNavigate} />;
  }
}

/** roleSentence says what the reader is on this project. */
export function roleSentence(view: Pick<ProjectView, "role">): string {
  if (!view.role) return "Administrator";
  return view.role === "lead" ? "You are a Lead" : `You are a ${ROLE_LABEL[view.role]}`;
}

/** headerChoices is the options a project holds for the choices every project carries, beside its name. */
export function headerChoices(view: Pick<ProjectView, "attributes">): { key: string; text: string }[] {
  return view.attributes.groups
    .filter((g) => g.on_every_project)
    .flatMap((g) => g.attributes.filter((a) => a.type === "choice").flatMap((a) => a.values.map((v, i) => ({ key: `${g.key}.${a.key}.${i}`, text: v.text ?? "" }))));
}

function ProjectHeader({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const leads = view.team.own.filter((m) => m.role === "lead");
  const crumbs = view.ancestors ?? (view.parent?.id ? [{ id: view.parent.id, name: view.parent.name, open: true }] : []);
  return (
    <>
      <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
        <button type="button" className="text-primary hover:underline" onClick={() => onNavigate("/projects")}>
          Projects
        </button>
        {crumbs.map((c, i) => (
          <span key={c.id || `closed-${i}`} className="flex items-center gap-1">
            <span aria-hidden="true">›</span>
            {c.open && c.id ? (
              <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(c.id!)}`)}>
                {c.name}
              </button>
            ) : (
              <span>A project you are not on</span>
            )}
          </span>
        ))}
        <span aria-hidden="true">›</span>
        <span>{view.name}</span>
      </nav>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold">{view.name}</h1>
          <Badge variant={view.status === "archived" ? "secondary" : "default"}>{view.status === "archived" ? "Archived" : "Active"}</Badge>
          {headerChoices(view).map((c) => (
            <Badge key={c.key} variant="outline">
              {c.text}
            </Badge>
          ))}
        </div>
        <span className="text-sm text-muted-foreground">
          {roleSentence(view)}
          {leads.length > 0 && ` · Led by ${leads.map(who).join(", ")}`}
        </span>
      </div>
      {view.description && <p className="max-w-3xl text-sm text-muted-foreground">{view.description}</p>}
    </>
  );
}
