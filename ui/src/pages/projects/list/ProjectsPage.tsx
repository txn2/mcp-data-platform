import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, CornerDownRight, FolderKanban, Plus, TriangleAlert, User } from "lucide-react";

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
  { id: "late", name: "With late work, most first", look: { ...EMPTY_LIST, filters: { late: ["yes"] }, sort: { key: "late", dir: "desc" } } },
  { id: "quiet", name: "Quiet the longest", look: { ...EMPTY_LIST, sort: { key: "updated", dir: "asc" } } },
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
  active: { title: "You are not on any project yet", text: "A project keeps everything for one piece of work together: its team, work, files, sites and tables. When someone adds you to one, it is listed here too." },
  archived: { title: "No archived projects", text: "A project that is finished can be archived on its Details. It is then found here." },
};

export const Late = ({ n }: { n: number }) => <span className="inline-flex items-center gap-1 whitespace-nowrap text-destructive"><TriangleAlert aria-hidden className="size-3.5" />{sayCount(n)} late</span>;

const Quiet = ({ children }: { children: React.ReactNode }) => <span className="text-muted-foreground">{children}</span>;

const COLUMNS: ListColumn<ProjectRow>[] = [
  { id: "led", label: "Led by", text: (p) => sayLeads(p.leads), width: 150, order: "text" },
  { id: "role", label: "Your role", text: (p) => roleName(p.role), width: 104, order: "text" },
  { id: "late", label: "Work", text: (p) => (p.late ? `${p.late} late` : "Nothing late"), cell: (p) => (p.late ? <Late n={p.late} /> : <Quiet>Nothing late</Quiet>), width: 110, order: "amount" },
];

const LAST: ListColumn<ProjectRow>[] = [
  { id: "open", label: "Open work", text: (p) => sayCount(p.open), width: 92, order: "amount", number: true, hidden: true },
  { id: "people", label: "People", text: (p) => sayCount(p.people), width: 74, order: "amount", number: true, hidden: true },
  { id: "updated", label: "Updated", text: (p) => sayWhen(new Date(p.updated_at)), cell: (p) => <When at={p.updated_at} />, width: 112, order: "time" },
  { id: "purpose", label: "Purpose", text: (p) => p.description || "Not said", cell: (p) => p.description || <Quiet>Not said</Quiet>, width: 240, order: "text" },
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

const underName = (p: ProjectRow, which: Which) => [p.parent_hidden && "In a project you cannot open", which === "all" && p.status === "archived" && "Archived"].filter(Boolean).join(" · ") || undefined;

const lineOf = (p: ProjectRow): React.ReactNode[] => [
  ...(aboveOf(p) ? [`in ${aboveOf(p)}`] : p.parent_hidden ? ["in a project you cannot open"] : []),
  ...(p.late ? [<Late key="late" n={p.late} />] : []),
  ...(p.status === "archived" ? ["Archived"] : []),
  `led by ${sayLeads(p.leads)}`,
  <When key="at" at={p.updated_at} />,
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

  const rowOf = (p: ProjectRow): ListRow => ({
    id: p.id,
    name: p.name,
    href: inBase(toProject(p.id)),
    onOpen: () => onNavigate(toProject(p.id)),
    mark: <Above project={p} levels={levels} />,
    under: underName(p, which),
    line: lineOf(p),
    only: p.leads[0]?.email ? [{ filter: "led", value: p.leads[0].email, label: "Only projects this person leads", icon: User }] : [],
    actions: [
      [{ id: "key", label: `Copy its key, ${p.key}`, icon: Copy, onSelect: () => copyText(p.key, "The key", `${p.key} copied`) }],
      mayDo(p.role).write && p.status === "active" ? [{ id: "sub", label: "New sub-project…", icon: Plus, reason: takesSubProject(p) ? undefined : TOO_DEEP, onSelect: () => setStarting({ inside: p }) }] : [],
    ],
  });
  const empty = which === "archived" ? EMPTY.archived : EMPTY.active;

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
        searchLabel="Search by name, lead or what it is for"
        views={views}
        parts={active + archived > 0 && (
          <SegmentedControl
            label="Show"
            value={which}
            onChange={onWhich}
            options={[{ value: "active", label: `Active ${sayCount(active)}` }, { value: "archived", label: `Archived ${sayCount(archived)}` }, { value: "all", label: "All" }]}
          />
        )}
        filters={[
          { id: "led", label: "Led by", options: list.choices("led") },
          { id: "role", label: "Your role", options: list.choices("role", roleName).map((o) => ({ ...o, help: ROLE_HELP[o.value] })) },
          { id: "parent", label: "Part of", options: list.choices("parent", (v) => ({ "": "None, it is on top", hidden: "A project you cannot open" })[v]) },
          { id: "late", label: "With late work", kind: "only", options: list.choices("late", () => "With late work") },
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
          {removed.length > 0 && <Note>This link also asked for an attribute that no longer exists. The filter was removed, so more projects are shown.</Note>}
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
  lead: "Changes everything, also the team",
  member: "Works on it: adds and changes items",
  viewer: "Reads",
  admin: "Opens every project, without being on the team",
};
