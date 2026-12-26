import { useState, type ReactNode } from "react";
import { Clock, Stamp, Undo2 } from "lucide-react";

import { useApprovalParts, useDecidedLately, useRequests, type RequestPart, type RequestRow } from "@/api/portal/hooks/requests";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useName } from "@/api/portal/hooks/names";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { openHere } from "@/components/ui/list-name";
import { sayInUse, type ListFilter } from "@/components/ui/list-filters";
import { Loading, LoadingRows } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Gap } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { toAddress, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { endsSoon, nearWords, requestPath, requestsPath, sayTimeLeft, STATUS } from "./words";
import { WithdrawDialog } from "./WithdrawDialog";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type List = ReturnType<typeof useRequests>;

/** What each part of the list is called, and what stands in it when there is nothing. */
const PARTS: Record<RequestPart, { emptyTitle: string; empty: string }> = {
  decide: { emptyTitle: "Nothing waits for your decision", empty: "When something needs your approval, it appears here and in your Inbox." },
  asked: { emptyTitle: "You have not asked for anything", empty: "When something you or your assistant do needs a yes from someone, you can follow it here." },
  all: { emptyTitle: "There are no requests yet", empty: "When something needs a yes from someone, it is listed here." },
};

function introOf(part: RequestPart, admin: boolean): string {
  if (part === "asked") return "Requests you made, with the decision on each.";
  if (part === "decide") return admin ? "Requests waiting for approval. You can approve or decline any of them." : "Requests waiting for approval that list you as an approver.";
  return admin ? "All past requests, with the decision on each." : "Requests you made, and requests that list you as an approver.";
}

const nameOfPart = (part: RequestPart, admin: boolean): string => ({ decide: "To decide", asked: "I asked", all: admin ? "Everyone’s" : "All I can see" })[part];

/** The filters that mean nothing in a part. They wait for the part they were set in. */
const UNUSED: Record<RequestPart, string[]> = { decide: ["status", "decided_by", "closed"], asked: ["by"], all: [] };

const readPart = (path: string): RequestPart | undefined => (["decide", "asked", "all"] as const).find((p) => path.endsWith(`#${p}`));

/** The requests that wait for a yes, and what became of the others (#3331). */
export function ApprovalsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const admin = useAuthStore((s) => s.isAdmin());
  // Somebody who is never asked to decide has one list, their own.
  const parts = useApprovalParts(!admin);
  if (!admin && parts.isLoading) {
    return <><PageHeader title="Approvals" /><Loading label="Loading requests"><LoadingRows rows={6} /></Loading></>;
  }
  const onlyAsks = !admin && parts.data !== undefined && parts.data.all.all === parts.data.asked.all;
  const part = onlyAsks ? "asked" : readPart(currentPath) ?? "decide";
  return <Requests key={part} part={part} admin={admin} tabs={!onlyAsks} currentPath={currentPath} onNavigate={onNavigate} />;
}

function Requests({ part, admin, tabs, currentPath, onNavigate }: { part: RequestPart; admin: boolean; tabs: boolean; currentPath: string; onNavigate: Navigate }) {
  const [whole, onWhole] = useListAddress(currentPath, onNavigate);
  const { state, waiting } = split(whole, part);
  const list = useRequests(part, state);
  const views = useListViews(`approvals-${part}`, []);
  const [withdraw, setWithdraw] = useState<RequestRow | null>(null);
  const counts = list.query.data?.parts;
  const open = (p: RequestPart) => {
    const at = requestsPath(p).split("#")[1];
    onNavigate(`/approvals${toAddress({ ...whole, page: 1, sort: null, view: null, flipped: [] })}${at ? `#${at}` : ""}`, { replace: true });
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Approvals" subtitle={introOf(part, admin)} />
      {tabs && (
        <Tabs value={part} onValueChange={(p) => open(p as RequestPart)}>
          <TabsList aria-label="Which requests">
            {(["decide", "asked", "all"] as const).map((p) => (
              <TabsTrigger key={p} value={p}>{nameOfPart(p, admin)}{counts && <span className="font-normal text-muted-foreground">{sayCount(counts[p].all)}</span>}</TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      )}
      <ListPage
        {...list}
        within="bar"
        title={nameOfPart(part, admin)}
        holds="The requests"
        nouns={["request", "requests"]}
        icon={Stamp}
        state={state}
        onState={(next) => onWhole({ ...next, filters: { ...waiting, ...next.filters } })}
        startSort={part === "decide" ? { key: "ends", dir: "asc" } : { key: "at", dir: "desc" }}
        nameLabel="What is asked"
        ranked={false}
        columns={columnsOf(part, list)}
        rowOf={(r) => rowOf(r, { part, list, typed: state.q.trim(), onNavigate, onWithdraw: setWithdraw })}
        filters={filtersOf(part, list)}
        searchLabel="Search by what is asked, why or who"
        views={views}
        notes={<StillSet filters={waiting} list={list} onRemove={() => onWhole({ ...whole, filters: state.filters })} />}
        {...PARTS[part]}
      />
      {!list.load && list.total === 0 && <Instead part={part} admin={admin} list={list} searched={tabs && state.q.trim() !== ""} onOpen={open} onNavigate={onNavigate} />}
      {withdraw && <WithdrawDialog request={withdraw} onClose={() => setWithdraw(null)} />}
    </div>
  );
}

/** The filters this part uses, and the ones that wait for another. */
function split(whole: ListState, part: RequestPart): { state: ListState; waiting: ListState["filters"] } {
  const filters = Object.entries(whole.filters);
  const waits = ([id, values]: [string, string[]]) => UNUSED[part].includes(id) && values.length > 0;
  return { state: { ...whole, filters: Object.fromEntries(filters.filter((f) => !waits(f))) }, waiting: Object.fromEntries(filters.filter(waits)) };
}

function StillSet({ filters, list, onRemove }: { filters: ListState["filters"]; list: List; onRemove: () => void }) {
  const set = Object.entries(filters);
  if (set.length === 0) return null;
  const all = filtersOf("all", list);
  const say = ([id, values]: [string, string[]]) => {
    const known = all.find((f) => f.id === id);
    const filter: ListFilter = { id, label: known?.label ?? id, options: values.map((value) => ({ value, label: wordFor(id, value) ?? list.nameOf(value), count: 0 })) };
    return sayInUse(filter, values);
  };
  return (
    <p className="text-muted-foreground">
      Still set, but not used in this tab: {set.map(say).join(", ")}.{" "}
      <Button type="button" variant="link" className="px-0" onClick={onRemove}>Remove</Button>
    </p>
  );
}

const wordFor = (filter: string, value: string): string | undefined => {
  if (filter === "status") return STATUS[value as keyof typeof STATUS]?.word;
  return { not_yet: "Not yet", nobody: "Nobody" }[value];
};

const status = (r: RequestRow) => <Status word={STATUS[r.status].word} />;

function Ends({ r }: { r: RequestRow }) {
  if (r.status !== "pending") return null;
  if (!r.expires_at) return <Gap kind="none">No end</Gap>;
  if (!endsSoon(r.expires_at)) return <>{sayTimeLeft(r.expires_at)}</>;
  return <span className="font-medium text-warn"><Clock aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{sayTimeLeft(r.expires_at)}</span>;
}

const sayEnds = (r: RequestRow): string => {
  if (r.status !== "pending") return "";
  return r.expires_at ? sayTimeLeft(r.expires_at) : "No end";
};

/** Who decided: a person, nobody when it was taken back or ran out, or not yet. */
function sayDecidedBy(r: RequestRow, nameOf: (email: string) => string): string {
  if (r.status === "pending") return "Not yet";
  if (!r.decided_by || r.status === "withdrawn" || r.status === "expired") return "Nobody";
  return r.decided_by === r.requested_by ? `${nameOf(r.decided_by)}, who asked` : nameOf(r.decided_by);
}

function columnsOf(part: RequestPart, { nameOf, query }: List): ListColumn<RequestRow>[] {
  const typeOf = (r: RequestRow) => query.data?.types.find((t) => t.type === r.type)?.label ?? "";
  const hidden: Record<RequestPart, string[]> = { decide: ["status", "decided_by", "closed", "agent"], asked: ["by", "ends", "agent"], all: ["ends", "agent", "closed"] };
  const closed = (r: RequestRow) => (r.closed_at ? sayWhen(new Date(r.closed_at)) : "Not yet");
  const columns: ListColumn<RequestRow>[] = [
    { id: "ends", label: "Time left", text: sayEnds, cell: (r) => <Ends r={r} />, width: 104, order: "time" },
    { id: "at", label: "Asked", text: (r) => sayWhen(new Date(r.created_at)), width: 100, order: "time" },
    { id: "by", label: "Asked by", text: (r) => nameOf(r.requested_by), width: 150, order: "text" },
    { id: "status", label: "Status", text: (r) => STATUS[r.status].word, cell: status, width: 180, order: "text" },
    { id: "type", label: "Type", text: typeOf, width: 160, order: "text" },
    { id: "decided_by", label: "Decided by", text: (r) => sayDecidedBy(r, nameOf), width: 170, order: "text" },
    { id: "closed", label: "Closed", text: closed, width: 110, order: "time" },
    { id: "agent", label: "Asked with", text: (r) => (r.by_agent ? "An assistant" : "The portal"), width: 110 },
  ];
  return columns.map((c) => (hidden[part].includes(c.id) ? { ...c, hidden: true } : c));
}

function filtersOf(part: RequestPart, { choices, query }: List): ListFilter[] {
  const means = (value: string) => query.data?.types.find((t) => t.type === value)?.means;
  const all: ListFilter[] = [
    { id: "type", label: "Type", options: choices("type").map((o) => ({ ...o, help: means(o.value) })) },
    { id: "status", label: "Status", options: choices("status", (v) => wordFor("status", v)).map((o) => ({ ...o, help: STATUS[o.value as keyof typeof STATUS]?.help })) },
    { id: "by", label: "Asked by", options: choices("by") },
    { id: "at", label: "When", kind: "days", options: choices("at") },
    { id: "decided_by", label: "Decided by", options: choices("decided_by", (v) => wordFor("decided_by", v)) },
    { id: "agent", label: "Asked with an assistant", kind: "only", options: choices("agent") },
  ];
  return all.filter((f) => !UNUSED[part].includes(f.id));
}

interface RowOptions {
  part: RequestPart;
  list: List;
  typed: string;
  onNavigate: Navigate;
  onWithdraw: (r: RequestRow) => void;
}

function rowOf(r: RequestRow, { part, list, typed, onNavigate, onWithdraw }: RowOptions): ListRow {
  const path = requestPath(r.id);
  const inReason = typed !== "" && r.reason && !holds(r.asks, typed) && holds(r.reason, typed);
  const why = inReason ? `“${nearWords(r.reason!, typed)}”` : undefined;
  return {
    id: r.id,
    name: r.asks,
    href: inBase(path),
    onOpen: () => onNavigate(path),
    under: why,
    line: [why, ...lineOf(r, part, list.nameOf)].filter(Boolean),
    actions: r.can_withdraw ? [[{ id: "withdraw", label: "Withdraw…", icon: Undo2, onSelect: () => onWithdraw(r) }]] : undefined,
  };
}

const holds = (text: string, typed: string) => typed.toLowerCase().split(/\s+/).some((w) => text.toLowerCase().includes(w));

/** The facts under its name on a phone. */
function lineOf(r: RequestRow, part: RequestPart, nameOf: List["nameOf"]): ReactNode[] {
  const ends = r.status === "pending" && r.expires_at;
  return [
    part !== "decide" && <span key="status">{STATUS[r.status].word}</span>,
    ends && <span key="ends" className={endsSoon(ends) ? "font-medium text-warn" : undefined}>ends {sayTimeLeft(ends)}</span>,
    sayWhen(new Date(r.created_at)),
    part !== "asked" && nameOf(r.requested_by),
  ];
}

/** An empty list says where to look next. */
function Instead({ part, admin, list, searched, onOpen, onNavigate }: { part: RequestPart; admin: boolean; list: List; searched: boolean; onOpen: (part: RequestPart) => void; onNavigate: Navigate }) {
  if (searched) return <Elsewhere part={part} admin={admin} found={list.query.data?.parts} onOpen={onOpen} />;
  return part === "decide" && list.all === 0 ? <DecidedLately admin={admin} onNavigate={onNavigate} onAll={() => onOpen("all")} /> : null;
}

/** Where else the same words find something, when they find nothing here. */
function Elsewhere({ part, admin, found, onOpen }: { part: RequestPart; admin: boolean; found?: Record<RequestPart, { total: number }>; onOpen: (part: RequestPart) => void }) {
  const others = (["decide", "asked", "all"] as const).filter((p) => p !== part && (found?.[p].total ?? 0) > 0);
  if (others.length === 0) return null;
  return (
    <p className="rounded-lg border bg-card px-4 py-3">
      The same search finds something elsewhere:{" "}
      {others.map((p) => <Button key={p} type="button" variant="link" className="mr-3 px-0" onClick={() => onOpen(p)}>{plural(found![p].total, "request")} in “{nameOfPart(p, admin)}”</Button>)}
    </p>
  );
}

/** With nothing to decide, what was decided lately is what people look for next. */
function DecidedLately({ admin, onNavigate, onAll }: { admin: boolean; onNavigate: Navigate; onAll: () => void }) {
  const rows = useDecidedLately(true).data?.items ?? [];
  if (rows.length === 0) return null;
  return (
    <section aria-labelledby="decided-lately" className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1 rounded-lg border bg-card p-4">
      <h2 id="decided-lately" className="font-semibold">Decided in the last 7 days</h2>
      <ul className="w-full">{rows.map((r) => <Lately key={r.id} r={r} onNavigate={onNavigate} />)}</ul>
      <Button type="button" variant="link" className="px-0" onClick={onAll}>{admin ? "Show everyone’s requests" : "Show all I can see"}</Button>
    </section>
  );
}

function Lately({ r, onNavigate }: { r: RequestRow; onNavigate: Navigate }) {
  const asked = useName(r.requested_by) ?? r.requested_by;
  const decided = useName(r.decided_by) ?? r.decided_by;
  const path = requestPath(r.id);
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-4 gap-y-0.5 border-b py-2">
      <span className="grid min-w-0">
        <a href={inBase(path)} onClick={openHere(() => onNavigate(path))} className="font-medium wrap-anywhere hover:text-link hover:underline max-md:py-1.5">{r.asks}</a>
        <span className="text-xs text-muted-foreground">{asked} asked</span>
      </span>
      <span className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground">
        {status(r)}{r.status !== "expired" && ` by ${r.decided_by === r.requested_by ? `${decided}, who asked` : decided}`}, {r.closed_at && sayWhen(new Date(r.closed_at))}
      </span>
    </li>
  );
}
