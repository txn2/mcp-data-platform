import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, CornerDownRight, FolderKanban, Plus, TriangleAlert, User } from "lucide-react";

import { useStars } from "@/api/portal/hooks/library";
import type { ServerList } from "@/api/list";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useAllProjects, useProjectList } from "@/api/portal/hooks/projectList";
import { PROJECTS, type ProjectRow } from "@/api/portal/hooks/projectHeader";
import { AttributeFilterButton } from "@/components/attributes/AttributeFilterButton";
import { attributeColumns, attributeFilters } from "@/components/attributes/attributeList";
import { OldFilter } from "@/components/attributes/OldFilter";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount, sayWhen } from "@/lib/values";
import { mayDo, roleName, sayLeads, takesSubProject, TOO_DEEP, toProject, type Navigate } from "../words";
import { NewProjectSheet } from "./NewProjectSheet";

const READY: ListView[] = [
  { id: "mine", name: "Projects I lead", look: { ...EMPTY_LIST, filters: { role: ["lead"] } } },
  { id: "late", name: "Most overdue work", look: { ...EMPTY_LIST, filters: { late: ["yes"] }, sort: { key: "late", dir: "desc" } } },
  { id: "quiet", name: "Least recently updated", look: { ...EMPTY_LIST, sort: { key: "updated", dir: "asc" } } },
];

type Which = "active" | "archived" | "all";

/** Which projects are shown is a part of the address, and no filter: without it, the active ones. */
function useWhich(state: ListState, onState: (s: ListState) => void) {
  const { status, ...filters } = state.filters;
  const which = (status?.[0] ?? "active") as Which;
  const withWhich = (next: ListState, w: Which): ListState => ({ ...next, filters: { ...next.filters, status: w === "active" ? [] : [w] } });
  return {
    which,
    shown: { ...state, filters },
    asked: { ...state, filters: { ...filters, status: which === "all" ? [] : [which] } },
    onShown: (next: ListState) => onState(withWhich(next, which)),
    onWhich: (w: Which) => onState(withWhich({ ...state, filters, page: 1 }, w)),
  };
}

/** What a search leaves is not how many there are to switch to: those are asked for apart. */
function useCounts(narrowed: boolean, data?: ServerList<ProjectRow>) {
  const everything = useAllProjects(narrowed).data;
  const from = (narrowed && everything) || data;
  const count = (w: Which) => from?.filters?.status?.find((v) => v.value === w)?.count ?? 0;
  return { active: count("active"), archived: count("archived"), all: from?.all };
}

const EMPTY = {
  active: { title: "No projects yet", text: "A project is a shared space for a team, with work items, pages, files and other items. Projects you are added to appear here." },
  archived: { title: "No archived projects", text: "Archived projects appear here. You can archive a project on its Details page." },
};

export const Late = ({ n }: { n: number }) => <span className="inline-flex items-center gap-1 whitespace-nowrap text-destructive"><TriangleAlert aria-hidden className="size-3.5" />{sayCount(n)} overdue</span>;

const Quiet = ({ children }: { children: React.ReactNode }) => <span className="text-muted-foreground">{children}</span>;

const COLUMNS: ListColumn<ProjectRow>[] = [
  { id: "led", label: "Leads", text: (p) => sayLeads(p.leads), width: 150, order: "text" },
  { id: "role", label: "Your role", text: (p) => roleName(p.role), width: 104, order: "text" },
  { id: "late", label: "Work items", text: (p) => (p.late ? `${p.late} overdue` : "Nothing overdue"), cell: (p) => (p.late ? <Late n={p.late} /> : <Quiet>Nothing overdue</Quiet>), width: 110, order: "amount" },
];

const LAST: ListColumn<ProjectRow>[] = [
  { id: "open", label: "Open work items", text: (p) => sayCount(p.open), width: 92, order: "amount", number: true, hidden: true },
  { id: "people", label: "People", text: (p) => sayCount(p.people), width: 74, order: "amount", number: true, hidden: true },
  { id: "updated", label: "Updated", text: (p) => sayWhen(new Date(p.updated_at)), cell: (p) => <When at={p.updated_at} />, width: 112, order: "time" },
  { id: "purpose", label: "Description", text: (p) => p.description || "None", cell: (p) => p.description || <Quiet>None</Quiet>, width: 240, order: "text" },
];

const aboveOf = (p: ProjectRow) => p.path?.[p.path.length - 1]?.name;
/** The list stands in the order of its levels until something else is asked for. */
const isNarrowed = (s: ListState, gone: string[]) => s.q.trim() !== "" || Object.entries(s.filters).some(([name, v]) => v.length > 0 && !gone.includes(name));

function Above({ project: p, levels }: { project: ProjectRow; levels: boolean }) {
  const above = aboveOf(p);
  if (!above) return null;
  if (levels && p.level > 0) {
    return <span className="inline-flex shrink-0 text-muted-foreground" style={{ paddingLeft: (p.level - 1) * 18 + 2 }}><CornerDownRight aria-hidden className="size-3.5" /><span className="sr-only">In {above}: </span></span>;
  }
  return <span className="max-w-2/5 shrink truncate text-muted-foreground" title={p.path!.map((x) => x.name).join(" › ")}>{above} ›</span>;
}

const underName = (p: ProjectRow, which: Which) => [p.parent_hidden && "In a project without access", which === "all" && p.status === "archived" && "Archived"].filter(Boolean).join(" · ") || undefined;

const lineOf = (p: ProjectRow): React.ReactNode[] => [
  ...(aboveOf(p) ? [`in ${aboveOf(p)}`] : p.parent_hidden ? ["in a project without access"] : []),
  ...(p.late ? [<Late key="late" n={p.late} />] : []),
  ...(p.status === "archived" ? ["Archived"] : []),
  `led by ${sayLeads(p.leads)}`,
  <When key="at" at={p.updated_at} />,
];

const whichOptions = (counts?: { active: number; archived: number }) => [
  { value: "active" as const, label: counts ? `Active ${sayCount(counts.active)}` : "Active" },
  { value: "archived" as const, label: counts ? `Archived ${sayCount(counts.archived)}` : "Archived" },
  { value: "all" as const, label: "All" },
];

/** Every project a person can open (#3315). */
export function ProjectsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const { which, shown, asked, onShown, onWhich } = useWhich(state, onState);
  const list = useProjectList(asked);
  const views = useListViews("projects", READY);
  const [starting, setStarting] = useState<{ inside?: { id: string; name: string } } | null>(null);
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: PROJECTS });
  const { data } = list.query;
  const attributes = useMemo(() => data?.attributes ?? [], [data]);
  const removed = data?.removed_filters ?? [];
  const narrowed = isNarrowed(shown, removed);
  const { active, archived, all } = useCounts(narrowed, data);
  const levels = shown.sort === null && !narrowed;

  const stars = useStars("project");
  const rowOf = (p: ProjectRow): ListRow => ({
    id: p.id,
    name: p.name,
    href: inBase(toProject(p.id)),
    onOpen: () => onNavigate(toProject(p.id)),
    mark: <Above project={p} levels={levels} />,
    under: underName(p, which),
    line: lineOf(p),
    ...stars(p.id),
    only: p.leads[0]?.email ? [{ filter: "led", value: p.leads[0].email, label: "Show projects led by this person", icon: User }] : [],
    actions: [
      [{ id: "key", label: `Copy key ${p.key}`, icon: Copy, onSelect: () => copyText(p.key, "The key", `${p.key} copied`) }],
      mayDo(p.role).write && p.status === "active" ? [{ id: "sub", label: "New sub-project…", icon: Plus, reason: takesSubProject(p) ? undefined : TOO_DEEP, onSelect: () => setStarting({ inside: p }) }] : [],
    ],
  });
  const empty = which === "archived" ? EMPTY.archived : EMPTY.active;

  const waits = list.load === "loading";
  return (
    <>
      <ListPage
        {...list}
        all={{ active, archived, all }[which]}
        title="Projects"
        nouns={["project", "projects"]}
        icon={FolderKanban}
        state={shown}
        onState={onShown}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        columns={[...COLUMNS, ...LAST, ...attributeColumns<ProjectRow>(attributes)]}
        rowOf={rowOf}
        searchLabel="Search projects"
        views={views}
        parts={(waits || active + archived > 0) && <SegmentedControl label="Show" value={which} onChange={onWhich} options={whichOptions(waits ? undefined : { active, archived })} />}
        filters={[
          { id: "led", label: "Leads", options: list.choices("led") },
          { id: "role", label: "Your role", options: list.choices("role", roleName).map((o) => ({ ...o, help: ROLE_HELP[o.value] })) },
          { id: "parent", label: "Parent project", options: list.choices("parent", (v) => ({ "": "Top level", hidden: "Project without access" })[v]) },
          { id: "late", label: "With overdue work", kind: "only", options: list.choices("late", () => "With overdue work") },
          ...attributeFilters(attributes, shown.filters, list.choices),
        ]}
        tools={
          <AttributeFilterButton
            attributes={attributes}
            filters={shown.filters}
            onFilters={(filters) => onShown({ ...shown, page: 1, filters })}
            choices={list.choices}
            nouns={["project", "projects"]}
            total={list.total}
            note="Only projects with this value are shown. Sub-projects are not included."
          />
        }
        action={<Button type="button" onClick={() => setStarting({})}><Plus aria-hidden />New project</Button>}
        notes={<>
          {removed.length > 0 && <Note>This link included a filter for an attribute that no longer exists. The filter was removed.</Note>}
          <OldFilter currentPath={currentPath} nameOf={(id) => attributes.find((a) => a.name === `a:${id}`)?.label} nouns="projects" onNavigate={onNavigate} />
        </>}
        emptyTitle={empty.title}
        empty={empty.text}
      />
      {starting && <NewProjectSheet inside={starting.inside} onClose={() => setStarting(null)} onNavigate={onNavigate} onChanged={again} />}
    </>
  );
}

const ROLE_HELP: Record<string, string> = {
  lead: "Full access, including the team",
  member: "Can add and edit items",
  viewer: "Can view and comment",
  admin: "Access to all projects as an administrator",
};
