import { useState } from "react";
import { Archive, ArchiveRestore, Copy } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { useArchiveItems, useWorkList, type ArchiveResult, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { useNames } from "@/api/portal/hooks/names";
import { useAttributeGroups, useFilterGroups } from "@/api/portal/hooks/attributes";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { termFilters, useTermAddress } from "@/components/attributes/termList";
import { workColumns } from "@/components/attributes/workAttributes";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { useSelection } from "@/lib/useSelection";
import { plural, sayWhen } from "@/lib/values";
import { toWork, type Navigate } from "../words";
import { ViewSwitch } from "./WorkTools";
import { useMe } from "./usePeople";
import { outcomeWord, short, type View } from "./workWords";

const OUTCOMES: Record<string, string> = { done: "Done", dropped: "Dropped", backlog: "Not closed" };
const endOf = (x: WorkItem) => (x.state === "closed" ? outcomeWord(x.outcome) : OUTCOMES.backlog!);

/** Finished and given-up work, off the board (#3575). It is read here, and a Lead puts it back. */
export function WorkArchive({ project, epics, boss, location, onView, onNavigate }: {
  project: string;
  epics: Epic[];
  boss: boolean;
  location: string;
  onView: (view: View) => void;
  onNavigate: Navigate;
}) {
  const [state, onState] = useTermAddress(location, onNavigate);
  const { data: groups } = useAttributeGroups("work_item");
  const { data: filterable } = useFilterGroups("work_item");
  const list = useWorkList(project, state, { archived: true, perPage: 50 });
  const chosen = useSelection(list.rows, (x) => x.id);
  const { restore, refused, busy, forget } = useRestore(project, chosen.clear);
  const me = useMe();
  const names = useNames(list.rows.flatMap((x) => [x.assignee, x.archived_by]));
  const nameOf = (email?: string) => (email?.toLowerCase() === me ? "You" : names[email?.toLowerCase() ?? ""] || email || "");

  const columns: ListColumn<WorkItem>[] = [
    { id: "reference", label: "Number", text: (x) => x.reference, width: 92, order: "amount" },
    { id: "epic", label: "Epic", text: (x) => x.epic_title, width: 150, order: "text" },
    { id: "person", label: "Assigned to", text: (x) => nameOf(x.assignee) || "Unassigned", width: 130, order: "text" },
    { id: "ended", label: "Outcome", text: endOf, width: 104 },
    { id: "closed", label: "Closed", text: (x) => (x.state === "closed" ? sayWhen(new Date(x.state_at)) : "Not closed"), cell: (x) => (x.state === "closed" ? <When at={x.state_at} /> : <span className="text-muted-foreground">Not closed</span>), width: 104, order: "time" },
    { id: "archived", label: "Archived", text: (x) => sayWhen(new Date(x.archived_at!)), cell: (x) => <When at={x.archived_at!} />, width: 104, order: "time" },
    { id: "by", label: "Archived by", text: (x) => nameOf(x.archived_by), width: 130, hidden: true },
    ...workColumns<WorkItem>(groups),
    ...(boss ? [{ id: "restore", label: "Restore", text: (x: WorkItem) => `Restore ${x.reference}`, cell: (x: WorkItem) => <Button type="button" variant="link" className="px-1" aria-label={`Restore ${short(x.title)}`} onClick={() => restore([x])}>Restore</Button>, width: 84 }] : []),
  ];
  const rowOf = (x: WorkItem): ListRow => ({
    id: x.id,
    name: x.title,
    href: inBase(toWork(project, x.reference)),
    onOpen: () => onNavigate(toWork(project, x.reference)),
    line: [x.reference, endOf(x), short(x.epic_title, 40), <span key="at">archived <When at={x.archived_at!} /> by {x.archived_by?.toLowerCase() === me ? "you" : nameOf(x.archived_by)}</span>],
    actions: [
      boss ? [{ id: "restore", label: "Restore", icon: ArchiveRestore, onSelect: () => restore([x]) }] : [],
      [{ id: "copy", label: `Copy ${x.reference}`, icon: Copy, onSelect: () => copyText(x.reference, "The number", `${x.reference} copied`) }],
    ],
  });

  return (
    <ListPage
      {...list}
      title="Archive"
      within="bar"
      parts={<ViewSwitch view="archive" onView={onView} />}
      nouns={["archived item", "archived items"]}
      icon={Archive}
      state={state}
      onState={onState}
      startSort={{ key: "archived", dir: "desc" }}
      ranked={false}
      nameLabel="Title"
      columns={columns}
      rowOf={rowOf}
      wraps
      searchLabel="Search archive"
      filters={[
        { id: "epic", label: "Epic", options: list.choices("epic", (v) => epics.find((e) => e.id === v)?.title) },
        { id: "person", label: "Assigned to", options: list.choices("person", (v) => (v === "" ? "Unassigned" : nameOf(v))) },
        { id: "outcome", label: "Outcome", options: list.choices("outcome", (v) => OUTCOMES[v]) },
        { id: "closed", label: "Closed", kind: "days", options: list.choices("closed") },
        { id: "archived", label: "Archived", kind: "days", options: list.choices("archived") },
        ...termFilters(state.filters, filterable),
      ]}
      tools={<AttributeTermButton kind="work_item" manages={boss} filters={state.filters} onFilters={(filters) => onState({ ...state, page: 1, filters })} nouns={["archived item", "archived items"]} total={list.total} />}
      selection={boss ? { ids: chosen.ids, onChange: chosen.onChange, max: 200, running: busy ? "Restoring…" : undefined, actions: [[{ id: "restore", label: "Restore", icon: ArchiveRestore, onSelect: () => restore(chosen.items) }]] } : undefined}
      notes={refused && (
        <Note tone="warn" title={refused.length === 1 ? "The item could not be restored" : `${plural(refused.length, "item")} could not be restored`}>
          <ul>{refused.map((r) => <li key={r.ref}>{r.reason}</li>)}</ul>
          <Button type="button" variant="link" className="-ml-1 px-1 max-md:min-w-11" onClick={forget}>OK</Button>
        </Note>
      )}
      emptyTitle="The archive is empty"
      empty={boss ? "Archived work items appear here. To archive an item, use the menu of its card, or “Archive closed items” below the Closed column." : "Archived work items appear here. Leads can archive items that are in Closed or Backlog."}
    />
  );
}

function useRestore(project: string, onDone: () => void) {
  const [refused, setRefused] = useState<ArchiveResult["refused"] | null>(null);
  const back = useArchiveItems(project, "restore");
  const away = useArchiveItems(project, "archive");
  const restore = (rows: WorkItem[]) => {
    setRefused(null);
    back.mutate(rows.map((x) => x.id), {
      onSuccess: (out) => {
        onDone();
        if (out.refused.length > 0) setRefused(out.refused);
        const n = out.items.length;
        if (n > 0) toastWithUndo(n === 1 ? `“${short(out.items[0]!.title, 40)}” restored to the board` : `${plural(n, "work item")} restored to the board`, () => away.mutateAsync(out.items.map((x) => x.id)), () => undefined);
      },
      onError: (e) => setRefused([{ ref: "", reason: `${e.message} Nothing was changed.` }]),
    });
  };
  return { restore, refused, busy: back.isPending, forget: () => setRefused(null) };
}
