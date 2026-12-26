import { useState } from "react";
import { Eye, EyeOff, ListChecks, Wrench } from "lucide-react";

import { useShowing, useToolList, type ToolRow } from "@/api/admin/hooks/tools";
import { useListViews } from "@/api/portal/hooks/listViews";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { ListPage, type ListSelection } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { Groups, type GroupedBy } from "./Groups";
import { HideQuestion } from "./HideQuestion";
import { columnsOf, filtersOf, rowOf } from "./toolRows";
import { HidingRulesSheet } from "./visibility/HidingRulesSheet";
import { titleOf } from "./words";

const only = (filters: Record<string, string[]>) => ({ ...EMPTY_LIST, filters });
const READY: ListView[] = [
  { id: "hidden", name: "Hidden from assistants", look: only({ st: ["hidden"] }) },
  { id: "writes", name: "Can change data", look: only({ effect: ["changes", "unstated"] }) },
  { id: "failing", name: "Fails often", look: only({ st: ["failing"] }) },
  { id: "unused", name: "Not called", look: only({ use: ["not_called"] }) },
];

const BY = "by";
const MOST = 200;
const START = { key: "name", dir: "asc" } as const;
/** What the server calls the order by the shown name, and by the one assistants use. */
const ORDERS: Record<string, string> = { name: "title", code: "name" };

const RULES = "rules";

/** What the page keeps in its address beside the list's own choices: how the tools are listed, and whether the rules are open. */
function useAddress(currentPath: string, onNavigate: Navigate) {
  const [, route = "", search = ""] = /^([^?#]*)(\?[^#]*)?/.exec(currentPath) ?? [];
  const q = new URLSearchParams(search);
  const set = (key: string, value: string) => {
    if (value) q.set(key, value);
    else q.delete(key);
    if (key === BY) q.delete("page");
    onNavigate(`${route}${q.size ? `?${q}` : ""}`, { replace: true });
  };
  const by = q.get(BY);
  const grouped: GroupedBy | "" = by === "kind" || by === "conn" ? by : "";
  return { by: grouped, setBy: (next: GroupedBy | "") => set(BY, next), rules: q.get(RULES) !== null, setRules: (open: boolean) => set(RULES, open ? "open" : "") };
}

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** Groups are read in one page, in the order of the groups. */
function askedOf(state: ListState, by: GroupedBy | ""): ListState {
  if (by) return { ...state, page: 1, sort: { key: by, dir: "asc" } };
  return { ...state, sort: state.sort && { ...state.sort, key: ORDERS[state.sort.key] ?? state.sort.key } };
}

function Notes({ counted, readOnly }: { counted: boolean; readOnly: boolean }) {
  return (
    <>
      {!counted && <Note tone="warn" title="Call counts are not available.">Event recording is turned off on this server.</Note>}
      {readOnly && <Note>Hidden tools are set in the configuration file of the server and cannot be changed here.</Note>}
    </>
  );
}

function Listed({ by, onChange }: { by: GroupedBy | ""; onChange: (by: GroupedBy | "") => void }) {
  // A phone has no room for more than one word each.
  const short = useIsMobile();
  return (
    <SegmentedControl
      label="Group tools"
      value={by}
      onChange={onChange}
      options={[{ value: "", label: "No grouping", text: "List" }, { value: "kind", label: "Group by type", text: short ? "Type" : "By type" }, { value: "conn", label: "Group by connection", text: short ? "Connection" : "By connection" }]}
    />
  );
}

const NOT_READ = { counted: true, read_only: false, personas_total: 0 };
const INTRO = ["Tools that assistants can use.", "Tools that assistants can use. Call counts cover the last 24 hours."];

/** Groups are of everything, not of one page. */
const perPageOf = (by: GroupedBy | "") => (by ? MOST : undefined);
const countsOf = (list: ReturnType<typeof useToolList>, by: GroupedBy) => list.query.data?.filters[by] ?? [];

/** The tools assistants use, with how often each is called and who may use it (#3441). */
export function ToolsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const address = useAddress(currentPath, onNavigate);
  const { by } = address;
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useToolList(askedOf(state, by), perPageOf(by));
  const { counted, read_only: readOnly, personas_total } = list.query.data ?? NOT_READ;
  const ready = list.load !== "loading";
  const views = useListViews("tools", READY);
  const chosen = useSelection(list.rows, (t) => t.name);
  const showing = useShowing();
  const [hiding, setHiding] = useState<ToolRow[]>([]);
  const show = (tools: ToolRow[]) => showing.mutate({ action: "show", tools: tools.map((t) => ({ ...t, title: titleOf(t) })) }, { onSuccess: chosen.clear, onError: (e) => toast({ text: `The tools could not be shown: ${e.message}` }) });

  const selection: ListSelection | undefined = readOnly ? undefined : {
    ids: chosen.ids, onChange: chosen.onChange, running: showing.isPending ? "Showing…" : undefined, max: 500,
    actions: [[{ id: "hide", label: "Hide…", icon: EyeOff, onSelect: () => setHiding(chosen.items) }, { id: "show", label: "Show", icon: Eye, onSelect: () => show(chosen.items) }]],
  };
  const drawing = by && <Groups by={by} tools={list.rows} counts={countsOf(list, by)} total={list.total} counted={counted} go={onNavigate} onOnly={(id) => onState({ ...state, filters: { ...state.filters, [by]: id ? [id] : ["-", "*"] } })} />;

  return (
    <>
      <ListPage
        {...list}
        title="Tools"
        nouns={["tool", "tools"]}
        icon={Wrench}
        intro={INTRO[Number(counted || !ready)]}
        state={state}
        onState={onState}
        startSort={START}
        ranked={false}
        nameLabel="Tool"
        columns={columnsOf({ counted, personas_total })}
        rowOf={(t) => rowOf(t, { counted, readOnly, go: onNavigate, hide: (tool) => setHiding([tool]), show: (tool) => show([tool]) })}
        wraps
        filters={filtersOf(list, counted)}
        searchLabel="Search by name, purpose or connection"
        views={views}
        layouts={<Listed by={by} onChange={address.setBy} />}
        selection={selection}
        drawing={drawing || undefined}
        more={[[{ id: "rules", label: "Hidden tool rules…", icon: ListChecks, onSelect: () => address.setRules(true) }]]}
        notes={ready && <Notes counted={counted} readOnly={readOnly} />}
        empty="Connect a database, an API or an MCP server to add tools."
      />
      {address.rules && <HidingRulesSheet onClose={() => address.setRules(false)} />}
      {hiding.length > 0 && <HideQuestion tools={hiding} counted={counted} onClose={() => setHiding([])} onDone={chosen.clear} />}
    </>
  );
}
