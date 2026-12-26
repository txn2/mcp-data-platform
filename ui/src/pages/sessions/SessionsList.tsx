import { Copy, History } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useSessionList, type SessionRow } from "@/api/portal/hooks/sessions";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListFilter } from "@/components/ui/list-filters";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Gap } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { only } from "../activity/only";
import { KINDS, sayCaller, saySaved, sessionPath } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type List = ReturnType<typeof useSessionList>;

const LOOK = { q: EMPTY_LIST.q, sort: EMPTY_LIST.sort, flipped: EMPTY_LIST.flipped };
const VIEWS: ListView[] = [
  { id: "failed", name: "Failed in the last 7 days", look: { ...LOOK, filters: { at: ["7d"], failed: ["yes"] } } },
  { id: "saved", name: "Saved something", look: { ...LOOK, filters: { saved: ["yes"] } } },
];

/** Earlier conversations and runs (#3311): the reader's own, as a part of Activity, or everyone's. */
export function SessionsList({ all = false, currentPath, onNavigate }: { all?: boolean; currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useSessionList(all, state);
  const views = useListViews(all ? "all-sessions" : "sessions", VIEWS);
  const { retention_days: days, filling } = list.query.data ?? {};
  return (
    <ListPage
      {...list}
      title="Sessions"
      holds={all ? "The sessions" : "Your sessions"}
      within={all ? undefined : "bar"}
      nouns={["session", "sessions"]}
      intro={`A session is one conversation with an assistant, or one run.${days ? ` Sessions are kept for ${plural(days, "day")}.` : ""}`}
      icon={History}
      state={state}
      onState={onState}
      startSort={{ key: "at", dir: "desc" }}
      nameLabel="Topic"
      nameSorts={false}
      ranked={false}
      columns={columnsOf(all, list)}
      rowOf={(s) => rowOf(s, all, list, onNavigate)}
      filters={filtersOf(all, list)}
      searchLabel={all ? "Search by words, person or session number" : "Search by words or session number"}
      views={views}
      notes={filling && <Note>Older sessions are still being added after an update. The newest are already here.</Note>}
      empty={all ? "When someone works with an assistant or runs something, it is listed here." : "When you work with an assistant or run something, it is listed here, so that you find it again."}
    />
  );
}

const lastActive = (s: SessionRow) => (s.running ? "Running now" : sayWhen(new Date(s.last_active_at)));

function columnsOf(all: boolean, { nameOf }: List): ListColumn<SessionRow>[] {
  const person: ListColumn<SessionRow> = { id: "person", label: "Person", text: (s) => sayCaller(s.person, nameOf), width: 160, order: "text" };
  return [
    { id: "at", label: "Last active", text: lastActive, cell: (s) => (s.running ? <Status word="Running now" tone="wait" /> : lastActive(s)), width: 128, order: "time" },
    ...(all ? [person] : []),
    { id: "kind", label: "Kind", text: (s) => KINDS[s.kind].word, width: 140, order: "text" },
    { id: "calls", label: "Calls", text: (s) => sayCount(s.calls), width: 74, order: "amount", number: true },
    { id: "failed", label: "Failed", text: (s) => (s.failed ? sayCount(s.failed) : "None"), cell: (s) => (s.failed ? <Failed n={s.failed} /> : <Gap kind="none" />), width: 84, order: "amount", number: true },
    { id: "saved", label: "Saved", text: (s) => saySaved(s) || "Nothing", cell: (s) => saySaved(s) || <Gap kind="none">Nothing</Gap>, width: 150, order: "amount" },
    { id: "persona", label: "Persona", text: (s) => s.persona || "None", width: 120, hidden: true },
    { id: "number", label: "Number", text: (s) => s.id, cell: (s) => <span className="font-mono text-code">{s.id}</span>, width: 210, hidden: true },
  ];
}

const Failed = ({ n }: { n: number }) => <span className="font-medium text-destructive">{sayCount(n)}</span>;

function filtersOf(all: boolean, { choices }: List): ListFilter[] {
  return [
    { id: "at", label: "When", kind: "days", options: choices("at") },
    ...(all ? [{ id: "person", label: "Person", options: choices("person") }] : []),
    { id: "kind", label: "Kind", options: choices("kind", (k) => KINDS[k as SessionRow["kind"]]?.word).map((o) => ({ ...o, help: KINDS[o.value as SessionRow["kind"]]?.help })) },
    { id: "failed", label: "With failures", kind: "only", options: only(choices("failed"), "yes") },
    { id: "saved", label: "Saved something", kind: "only", options: only(choices("saved"), "yes") },
    { id: "persona", label: "Persona", options: choices("persona") },
  ];
}

function rowOf(s: SessionRow, all: boolean, { nameOf }: List, onNavigate: Navigate): ListRow {
  const path = sessionPath(all, s.id);
  return {
    id: s.id,
    name: s.title,
    href: inBase(path),
    onOpen: () => onNavigate(path),
    line: [
      lastActive(s),
      s.failed > 0 && <span key="failed" className="text-destructive">{sayCount(s.failed)} failed</span>,
      plural(s.calls, "call"),
      saySaved(s),
      KINDS[s.kind].word,
      all && sayCaller(s.person, nameOf),
    ].filter(Boolean),
    actions: [[{ id: "number", label: "Copy the session number", icon: Copy, onSelect: () => copyText(s.id, "The session number") }]],
  };
}
