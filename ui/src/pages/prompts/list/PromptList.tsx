import { useState, type ReactNode } from "react";
import { BookOpen, Folder, FolderPlus, MessageSquareText } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useNames } from "@/api/portal/hooks/names";
import { usePromptGroups } from "@/api/prompts/collections";
import { usePromptList } from "@/api/prompts/prompts";
import type { PromptRow, PromptShow } from "@/api/prompts/types";
import { AttributeChips } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { byAttributes } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { useChosen } from "@/pages/automations/parts/useChosen";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useAuthStore } from "@/stores/auth";
import { usePersonaNames } from "../parts/usePersonaNames";
import { PORTAL, titleOf, whyNotMine, type Navigate } from "../parts/words";
import type { useOwnAddress } from "./address";
import { aboutGroups, attributeColumns, promptColumns } from "./columns";
import { promptFilters } from "./filters";
import { MoveSheet } from "./MoveSheet";
import { promptRow } from "./promptRow";

const views: ListView[] = [{ id: "top", name: "Most used", look: { ...EMPTY_LIST, sort: { key: "runs", dir: "desc" } } }];

type Own = ReturnType<typeof useOwnAddress>;

/** Whose prompts these are, in the words of the page. */
function useOwner(rows: PromptRow[]) {
  const names = useNames(rows.flatMap((r) => [r.owner, r.shared_by]));
  return (p: PromptRow) => {
    if (p.system) return PORTAL;
    return p.mine ? "You" : (names[p.owner.toLowerCase()] ?? (p.owner || "Not known"));
  };
}

const EMPTY: Record<"mine" | "library", { title: string; text: string }> = {
  mine: { title: "You have no prompts yet", text: "Write a task down once, and run it again by its name. Or look for one in the library." },
  library: { title: "The library is empty", text: "A prompt appears here when an administrator approves it for everyone or for your persona. The owner asks for that on the page of the prompt." },
};

/** Which prompts the list holds: a tab, or both tabs while something is searched for or one collection is open. */
function shownOf(own: Own, state: ListState) {
  const collections = state.filters.collection?.length ?? 0;
  const searching = state.q.trim() !== "";
  const one = own.tab === "collection" && collections > 0;
  const tab: "mine" | "library" = own.tab === "library" ? "library" : "mine";
  const both = searching || one;
  const show: PromptShow = both ? "all" : tab;
  return { searching, one, several: collections > 1, tab, both, show, byGroup: own.grouped && !both };
}

type Shown = ReturnType<typeof shownOf>;

interface Props {
  own: Own;
  currentPath: string;
  onNavigate: Navigate;
  /** The tabs, over the list. */
  tabs: (shows: { mine?: number; library?: number }, both: boolean) => ReactNode;
  action: ReactNode;
}

/** What several prompts can be done to at once, and why not when none of them can. */
const bulkActions = (picked: PromptRow[], onMove: () => void, onAdd: () => void) => {
  const stuck = picked.length > 0 && picked.every((p) => !p.may_change);
  const first = picked.find((p) => !p.system) ?? picked[0];
  return [[
    { id: "move", label: "Move to a collection…", icon: Folder, reason: stuck && first ? whyNotMine(first) : undefined, onSelect: onMove },
    { id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: onAdd },
  ]];
};

/** The prompts the address asks for, and what the page says about them. */
function usePrompts(own: Own, state: ListState) {
  const shown = shownOf(own, state);
  const { tab, both, byGroup } = shown;
  const { list, shows, used, removed } = usePromptList({ state, show: shown.show, attributes: own.terms, grouped: byGroup });
  const { rows, choices } = list;
  const groups = usePromptGroups().data?.data ?? [];
  const naming = { ownerOf: useOwner(rows), personaOf: usePersonaNames() };
  const me = useAuthStore((s) => s.user?.email);
  const sameStatus = tab === "library" && !both;
  return {
    shown, list, shows, used, removed, naming,
    /** There is something to put in groups. */
    ordered: !both && rows.length > 0 && groups.length > 0,
    about: byGroup ? aboutGroups(groups, choices("collection")) : undefined,
    columns: [...promptColumns(naming, used, sameStatus), ...attributeColumns(rows)],
    filters: promptFilters({ choices, personaOf: naming.personaOf, me, used, status: !sameStatus || Boolean(state.filters.status?.length) }),
  };
}

/** My prompts, the library, or both while something is searched for (#3426, #3427). */
export function PromptList({ own, currentPath, onNavigate, tabs, action }: Props) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const { shown, list, shows, used, removed, naming, ordered, about, columns, filters } = usePrompts(own, state);
  const { tab, both } = shown;
  const chosen = useChosen(list.rows);
  const ownViews = useListViews("prompts", views);
  const [doing, setDoing] = useState<Doing | null>(null);

  return (
    <>
      <ListPage
        {...list}
        title="Prompts"
        nouns={["prompt", "prompts"]}
        icon={MessageSquareText}
        intro="A prompt is a task you wrote down once. Tell your AI assistant to run it by its name."
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        wraps
        columns={columns}
        rowOf={(p) => promptRow(p, { ...naming, used, both, about, onNavigate, onMove: () => setDoing({ what: "move", rows: [p] }), onAdd: () => setDoing({ what: "project", rows: [p] }) })}
        searchLabel="Search all prompts"
        views={ownViews}
        layouts={ordered ? <Order own={own} /> : undefined}
        parts={tabs(shows, both)}
        filters={filters}
        tools={<AttributeFilter kind="prompt" terms={own.terms} onChange={own.onTerms} total={list.total} />}
        narrowedBy={byAttributes(own.terms, own.onTerms)}
        notes={<>
          <Which {...shown} />
          {!used && <p className="text-muted-foreground">Runs and last run are not known yet.</p>}
          <AttributeChips kind="prompt" terms={own.terms} onChange={own.onTerms} />
          {removed.length > 0 && <Note>This link also asked for something that you cannot open. That filter was removed, so more prompts are shown.</Note>}
        </>}
        selection={{ ids: chosen.ids, onChange: chosen.onChange, max: chosen.max, actions: bulkActions(chosen.chosen(), () => setDoing({ what: "move", rows: chosen.chosen() }), () => setDoing({ what: "project", rows: chosen.chosen() })) }}
        action={action}
        emptyTitle={EMPTY[tab].title}
        empty={<>{EMPTY[tab].text} {tab === "mine" && <Button type="button" variant="link" className="px-1" onClick={() => own.onTab("library")}><BookOpen aria-hidden />Open the library</Button>}</>}
      />
      {doing && <Sheets doing={doing} onClose={() => setDoing(null)} onMoved={() => chosen.onChange(new Set())} onNavigate={onNavigate} />}
    </>
  );
}

interface Doing {
  what: "move" | "project";
  rows: PromptRow[];
}

/** The sheet for what was chosen in a menu. */
function Sheets({ doing: { what, rows }, onClose, onMoved, onNavigate }: { doing: Doing; onClose: () => void; onMoved: () => void; onNavigate: Navigate }) {
  if (what === "project") return <AddToProjectDialog kind="prompt" items={rows.map((p) => ({ id: p.id, name: titleOf(p) }))} onClose={onClose} onNavigate={onNavigate} />;
  return <MoveSheet rows={rows} onClose={onClose} onDone={() => { onClose(); onMoved(); }} />;
}

const Order = ({ own }: { own: Own }) => (
  <SegmentedControl
    label="Order of the list"
    value={own.grouped ? "group" : "one"}
    onChange={(v) => own.onGrouped(v === "group")}
    options={[{ value: "group", label: "By collection", text: "By collection" }, { value: "one", label: "One list", text: "One list" }]}
  />
);

/** Which prompts are shown while that is not one of the tabs. */
function Which({ searching, one, several }: Shown) {
  if (searching) return <p className="text-muted-foreground">Results come from your prompts and from the library.</p>;
  return one ? <p className="text-muted-foreground">All prompts of {several ? "these collections" : "this collection"}: yours and those of the library.</p> : null;
}
