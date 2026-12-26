import { History, User } from "lucide-react";

import { useChange, useChanges, type Change } from "@/api/admin/hooks/changes";
import { useListViews } from "@/api/portal/hooks/listViews";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { dayColumn } from "@/components/ui/list-days";
import type { ListView } from "@/components/ui/list-views";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { ActionMark } from "./ActionMark";
import { ChangeSheet } from "./ChangeSheet";
import { KIND_HELP } from "./words";

const READY: ListView[] = [
  { id: "texts", name: "Texts that assistants read", look: { ...EMPTY_LIST, filters: { kind: ["agent_instructions", "description", "tool_description"] } } },
  { id: "deleted", name: "Deleted", look: { ...EMPTY_LIST, filters: { act: ["deleted"] } } },
];

/** What a change did. That it was a change goes without saying. */
function Did({ change: { action, summary } }: { change: Change }) {
  if (action === "changed") return <>{summary}</>;
  return <><ActionMark action={action} />{action !== "original" && <span className="ml-2">{summary}</span>}</>;
}

const LONG_NAME = 40;
const LONG_LINE = 90;
const short = (text: string) => (text.length > LONG_LINE ? `${text.slice(0, LONG_LINE - 1)}…` : text);

/** Who changed the settings, attributes, connections, personas and platform texts (#3447). */
export function ChangeLogPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useChanges(state);
  const one = useChange(state, open, list);
  const views = useListViews("changes", READY);
  const recorded = list.query.data?.recorded !== false;

  const columns: ListColumn<Change>[] = [
    dayColumn("at", "When", (c) => c.at),
    { id: "by", label: "Person", text: (c) => list.nameOf(c.by), width: 140, order: "text" },
    { id: "did", label: "Change", text: (c) => (c.action === "original" ? "Back to the original" : c.summary), cell: (c) => <Did change={c} />, width: 160 },
    { id: "kind", label: "Kind", text: (c) => c.kind_name, width: 170, order: "text" },
  ];
  const rowOf = (c: Change): ListRow => ({
    id: String(c.id),
    name: c.name,
    href: open.href(String(c.id)),
    onOpen: () => open.onOpen(String(c.id)),
    line: [<ActionMark key="did" action={c.action} />, short(c.summary), list.nameOf(c.by)],
    only: [
      { filter: "what", value: c.thing, label: `Only changes of ${c.name.length > LONG_NAME ? "this" : c.name}` },
      { filter: "by", value: c.by, label: "Only changes of this person", icon: User },
    ],
  });

  return (
    <>
      <ListPage
        {...list}
        title="Change log"
        nouns={["change", "changes"]}
        icon={History}
        intro={list.load !== "loading" && recorded && "Who changed the settings, attributes, connections, personas and platform texts. Changes in the server’s configuration file are not listed."}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="What was changed"
        nameSorts={false}
        ranked={false}
        columns={columns}
        rowOf={rowOf}
        open={open.id}
        wraps
        filters={[
          { id: "at", label: "When", kind: "days", options: list.choices("at") },
          { id: "kind", label: "Kind", options: list.choices("kind").map((o) => ({ ...o, help: KIND_HELP[o.value] })) },
          { id: "what", label: "What was changed", options: list.choices("what") },
          { id: "by", label: "Person", options: list.choices("by") },
          { id: "act", label: "What was done", options: list.choices("act") },
        ]}
        searchLabel="Search by name, person or text"
        views={recorded ? views : undefined}
        emptyTitle={recorded ? undefined : "Changes are not recorded on this server"}
        empty={recorded ? "When someone saves a setting, a connection, a persona or a platform text, it is listed here." : "It has no database. Its settings come from the configuration file."}
      />
      {open.id && <ChangeSheet {...one} id={open.id} state={state} onShow={open.onStep} onNavigate={onNavigate} />}
    </>
  );
}
