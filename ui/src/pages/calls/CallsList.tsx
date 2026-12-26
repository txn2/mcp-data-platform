import { useState } from "react";
import { Ban, CircleCheck, Copy, History, PhoneCall, Undo2 } from "lucide-react";

import { useCallList, type CallRow, type FirstReview } from "@/api/portal/hooks/calls";
import { useListViews } from "@/api/portal/hooks/listViews";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { Action } from "@/components/ui/action-menu";
import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import type { ListView } from "@/components/ui/list-views";
import { Status } from "@/components/ui/status";
import { Gap } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayWhen } from "@/lib/values";
import { only } from "../activity/only";
import { sayCaller, sessionPath } from "../sessions/words";
import { ReviewSheet, useReview, type Asking } from "./ReviewSheet";
import { callerOf, callPath, inOneLine, KINDS, nameOf, RESULTS, sayReview, whatRan } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type List = ReturnType<typeof useCallList>;

const LOOK = { q: EMPTY_LIST.q, sort: EMPTY_LIST.sort, flipped: EMPTY_LIST.flipped };
const VIEWS: ListView[] = [
  { id: "review", name: "Waiting for review, most used first", look: { ...LOOK, filters: { review: ["waiting"] }, sort: { key: "reuse", dir: "desc" } } },
  { id: "failed", name: "Failed in the last 24 hours", look: { ...LOOK, filters: { at: ["24h"], result: ["failed"] } } },
];

const introOf = (all: boolean, days?: number) => `A call is a query or a request to a connected system${all ? "" : " that you or your assistant ran"}. Publish useful calls so that assistants of other people can find them.${days ? ` Unused calls are deleted after ${plural(days, "day")}.` : ""}`;

/** Every query and request (#3313): the reader's own, as a part of Activity, or everyone's with what waits for review. */
export function CallsList({ all = false, currentPath, onNavigate }: { all?: boolean; currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useCallList(all, state);
  const views = useListViews(all ? "all-calls" : "calls", VIEWS);
  const review = useReviewing(all);
  const waits = state.filters.review?.includes("waiting") ?? false;
  return (
    <>
      <ListPage
        {...list}
        title="Calls"
        holds={all ? "The calls" : "Your calls"}
        within={all ? undefined : "bar"}
        nouns={["call", "calls"]}
        intro={introOf(all, list.query.data?.retention_days)}
        icon={PhoneCall}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="Reason for the call"
        nameSorts={false}
        ranked={false}
        columns={columnsOf(all, list)}
        rowOf={(c) => rowOf(c, { all, list, onNavigate, review: review.actionsFor(c) })}
        filters={filtersOf(all, list)}
        searchLabel="Search by reason, query or request"
        views={views}
        emptyTitle={waits && list.all === 0 ? "No calls are waiting for review" : undefined}
        empty="Queries and API requests that you or your assistants run appear here. Calls made by automations are not listed."
      />
      {review.sheet}
    </>
  );
}

/** Reviewing from the list: the question that is open, and what each row offers. */
function useReviewing(all: boolean) {
  const { run } = useReview(all);
  const [asked, setAsked] = useState<{ act: Asking; call: CallRow } | null>(null);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const first = ({ review, by }: FirstReview) => toast({ text: `Nothing was changed, because ${by || "someone else"} ${review} this call first.` });
  const putBack = (id: string) => void run(id, "put-back").catch((e: Error) => toast({ text: `The call could not be returned to the review list. ${e.message}` }));
  const actionsFor = (call: CallRow): Action[] => {
    if (call.review === "waiting") {
      return [
        { id: "publish", label: "Publish…", icon: CircleCheck, onSelect: () => setAsked({ act: "promote", call }) },
        { id: "decline", label: "Decline…", icon: Ban, onSelect: () => setAsked({ act: "reject", call }) },
      ];
    }
    if (!all && !decidedByOwner(call)) return [];
    if (call.review === "published") return [{ id: "unpublish", label: "Unpublish…", icon: Undo2, onSelect: () => setAsked({ act: "unpublish", call }) }];
    return call.review === "declined" ? [{ id: "put-back", label: "Return to review", icon: Undo2, onSelect: () => putBack(call.id) }] : [];
  };
  const id = asked?.call.id ?? "";
  const sheet = asked && <ReviewSheet all={all} asking={asked.act} call={asked.call} note={notes[id] ?? ""} onNote={(note) => setNotes({ ...notes, [id]: note })} onClose={() => setAsked(null)} onFirst={first} />;
  return { actionsFor, sheet };
}

/** On their own list a person takes back only what they decided. The page of a call says it (can_take_back), a row does not. */
function decidedByOwner({ promoted_by, rejected_by, user_id, user_email }: CallRow): boolean {
  const by = promoted_by ?? rejected_by;
  return Boolean(by) && (by === user_id || by!.toLowerCase() === user_email?.toLowerCase());
}

const Result = ({ call }: { call: CallRow }) => <Status word={RESULTS[call.outcome].word} tone={RESULTS[call.outcome].tone} />;
const again = (c: CallRow) => (c.reuse_count > 0 ? plural(c.reuse_count, "session") : "None");

function columnsOf(all: boolean, { nameOf: called }: List): ListColumn<CallRow>[] {
  const person: ListColumn<CallRow> = { id: "person", label: "Person", text: (c) => sayCaller(callerOf(c), called), width: 150, order: "text" };
  const ran: ListColumn<CallRow> = { id: "ran", label: "Query or request", text: (c) => inOneLine(whatRan(c)).slice(0, 60), cell: (c) => <span className="block truncate font-mono text-code">{inOneLine(whatRan(c)).slice(0, 200)}</span>, width: 250 };
  const reuse: ListColumn<CallRow> = { id: "reuse", label: "Reused in", text: again, cell: (c) => (c.reuse_count > 0 ? again(c) : <Gap kind="none" />), width: 118, order: "amount" };
  // Where there is no room for both, how often it was used again says more to whoever reviews it.
  return [
    { id: "at", label: "When", text: (c) => sayWhen(new Date(c.created_at)), width: 112, order: "time" },
    ...(all ? [person] : []),
    { id: "result", label: "Result", text: (c) => RESULTS[c.outcome].word, cell: (c) => <Result call={c} />, width: 104, order: "text" },
    { id: "connection", label: "Connection", text: (c) => c.connection || "None", width: 140, order: "text" },
    ...(all ? [reuse, ran] : [ran, reuse]),
    { id: "kind", label: "Type", text: (c) => KINDS[c.kind].word, width: 110, order: "text", hidden: true },
    { id: "review", label: "Published", text: sayReview, width: 150, order: "text", hidden: true },
  ];
}

const helped = <K extends string>(choices: FilterChoice[], words: Record<K, { help: string }>): FilterChoice[] => choices.map((c) => ({ ...c, help: words[c.value as K]?.help }));

function filtersOf(all: boolean, { choices }: List): ListFilter[] {
  const review: ListFilter = { id: "review", label: "Waiting for review", kind: "only", options: only(choices("review"), "waiting") };
  const others: ListFilter[] = [
    { id: "at", label: "When", kind: "days", options: choices("at") },
    ...(all ? [{ id: "person", label: "Person", options: choices("person") }] : []),
    { id: "connection", label: "Connection", options: choices("connection") },
    { id: "result", label: "Result", options: helped(choices("result", (v) => RESULTS[v as CallRow["outcome"]]?.word), RESULTS) },
    { id: "kind", label: "Type", options: helped(choices("kind", (v) => KINDS[v as CallRow["kind"]]?.word), KINDS) },
    { id: "tool", label: "Tool", options: choices("tool") },
  ];
  // Reviewing is what an administrator comes here for.
  return all ? [review, ...others] : [...others.slice(0, 3), review, ...others.slice(3)];
}

interface RowOptions {
  all: boolean;
  list: List;
  review: Action[];
  onNavigate: Navigate;
}

function rowOf(c: CallRow, { all, list, review, onNavigate }: RowOptions): ListRow {
  const path = callPath(all, c.id);
  const { session_id: session } = c;
  const copy = { id: "copy", label: c.kind === "api" ? "Copy request" : "Copy query", icon: Copy, onSelect: () => copyText(whatRan(c), c.kind === "api" ? "The request" : "The query") };
  return {
    id: c.id,
    name: nameOf(c),
    href: inBase(path),
    onOpen: () => onNavigate(path),
    line: [
      <Result key="result" call={c} />,
      sayWhen(new Date(c.created_at)),
      c.connection,
      c.reuse_count > 0 && `reused in ${again(c)}`,
      all && sayCaller(callerOf(c), list.nameOf),
      c.purpose ? inOneLine(whatRan(c)).slice(0, 80) : "no reason given",
    ].filter(Boolean),
    actions: [[copy, ...(session ? [{ id: "session", label: "Open session", icon: History, onSelect: () => onNavigate(sessionPath(all, session)) }] : [])], review],
  };
}
