import { useState } from "react";
import { AppWindow, FileUp, Plus } from "lucide-react";

import { useApplicationList, type AppRow } from "@/api/applications/list";
import { useListViews } from "@/api/portal/hooks/listViews";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { OldFilter } from "@/components/attributes/OldFilter";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useAuthStore } from "@/stores/auth";
import { columnsOf, filtersOf, inGroups, rowOf, type Shown } from "./list/appRows";
import { ImportSheet } from "./make/ImportSheet";
import { NewApplicationSheet } from "./make/NewApplicationSheet";
import { pageOf, type Navigate } from "./words";

const EVERY_ROW = 200;
const GROUPED = "group";

const readyViews = (me: string): ListView[] => [
  { id: "mine", name: "My applications", look: { ...EMPTY_LIST, filters: { owner: [me] } } },
  { id: "serious", name: "Most serious first", look: { ...EMPTY_LIST, sort: { key: "status", dir: "desc" } } },
];

/** Whether the list stands in groups is a part of its address, so that a link shows it too. */
function useGrouped(currentPath: string, onNavigate: Navigate): [boolean, (on: boolean) => void] {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const query = new URLSearchParams(search);
  return [query.get(GROUPED) === "project", (on) => {
    if (on) query.set(GROUPED, "project");
    else query.delete(GROUPED);
    query.delete("page");
    onNavigate(`${route}${query.size ? `?${query}` : ""}`, { replace: true });
  }];
}

/** The rows as the page shows them: one for each application, or one for each project it is in. */
function useShown(rows: AppRow[], grouped: boolean): Shown[] {
  const [whole, setWhole] = useState<ReadonlySet<string>>(new Set());
  if (!grouped) return rows.map((app) => ({ app }));
  const turn = (id: string) => setWhole((was) => new Set(was.has(id) ? [...was].filter((x) => x !== id) : [...was, id]));
  return inGroups(rows, whole, (id, name, count, all) => (
    <Button type="button" variant="link" size="xs" className="px-1" aria-label={`${all ? "Show fewer" : `Show all ${count}`} in ${name}`} onClick={() => turn(id)}>{all ? "Show fewer" : `Show all ${count}`}</Button>
  ));
}

function Attention({ all, serious, state, onState }: { all: number; serious: number; state: ListState; onState: (s: ListState) => void }) {
  return (
    <SegmentedControl
      label="Show"
      value={(state.filters.attention ?? []).includes("yes") ? "serious" : "all"}
      onChange={(v) => onState({ ...state, page: 1, filters: { ...state.filters, attention: v === "serious" ? ["yes"] : [] } })}
      options={[{ value: "all", label: "All applications", text: `All ${all}` }, { value: "serious", label: "Only applications that need attention", text: `Needs attention ${serious}` }]}
    />
  );
}

const INTRO = "An application is one system: automations, webhook sources, sites and a database that belong together. A release puts the newest saved versions of its automations into use together and updates its database.";
/** What is said where nothing is listed. */
const EMPTY = { empty: "Create an application for a system that has several automations, a site or a database of its own. You can then test it before people use it." };
const CALM = { emptyTitle: "No application needs attention", empty: "All parts are released and no problems were found." };

/** The controls above the rows, once there is something to narrow. */
function controlsOf(list: ReturnType<typeof useApplicationList>, state: ListState, onState: (s: ListState) => void, [grouped, setGrouped]: ReturnType<typeof useGrouped>) {
  // Both count what the search and the other filters leave.
  const counted = (value: string) => list.query.data?.filters.attention?.find((v) => v.value === value)?.count ?? 0;
  const serious = counted("yes");
  const calm = (state.filters.attention ?? []).includes("yes") && serious === 0;
  return {
    ...(calm ? CALM : EMPTY),
    ...(list.all ? { parts: <Attention all={serious + counted("no")} serious={serious} state={state} onState={onState} />, tools: <CheckField label="Group by project" value={grouped} onChange={setGrouped} /> } : {}),
  };
}

/** The systems people build here, and which of them need somebody (#3366). */
export function ApplicationsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const grouping = useGrouped(currentPath, onNavigate);
  const list = useApplicationList(state, grouping[0] ? EVERY_ROW : undefined);
  const admin = useAuthStore((s) => s.isAdmin());
  const views = useListViews("applications", readyViews(useAuthStore((s) => s.user?.email ?? "")));
  const [adding, setAdding] = useState<AppRow | null>(null);
  const [making, setMaking] = useState<"new" | "import" | null>(null);
  const rows = useShown(list.rows, grouping[0]);
  const doing = { go: onNavigate, nameOf: list.nameOf, onAgain: list.onAgain, addToProject: setAdding };

  return (
    <>
      <ListPage<Shown>
        {...list}
        rows={rows}
        title="Applications"
        nouns={["application", "applications"]}
        icon={AppWindow}
        intro={INTRO}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        wraps
        columns={columnsOf(doing)}
        notes={<OldFilter currentPath={currentPath} nameOf={(id) => list.rows.flatMap((r) => r.attributes ?? []).find((a) => a.filter === `attr.${id}`)?.label} nouns="applications" onNavigate={onNavigate} />}
        rowOf={(r) => rowOf(r, doing)}
        filters={filtersOf(list)}
        partFilter="attention"
        searchLabel="Search by name, description or owner"
        views={views}
        action={<Button type="button" onClick={() => setMaking("new")}><Plus aria-hidden />New application</Button>}
        more={admin ? [[{ id: "import", label: "Import an application…", hint: "From another portal", icon: FileUp, onSelect: () => setMaking("import") }]] : undefined}
        {...controlsOf(list, state, onState, grouping)}
      />
      {making === "new" && <NewApplicationSheet onClose={() => setMaking(null)} onMade={(app) => onNavigate(pageOf(app.id))} />}
      {making === "import" && <ImportSheet onClose={() => setMaking(null)} onNavigate={onNavigate} />}
      {adding && <AddToProjectDialog kind="application" items={[{ id: adding.name, name: adding.name }]} onClose={() => setAdding(null)} onNavigate={onNavigate} />}
    </>
  );
}
