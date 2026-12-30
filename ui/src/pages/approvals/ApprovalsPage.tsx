import { useState, type ReactNode } from "react";
import { Clock, Stamp, Undo2 } from "lucide-react";

import { useApprovalParts, useDecidedLately, useRequests, type RequestPart, type RequestRow } from "@/api/portal/hooks/requests";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useName, useNames } from "@/api/portal/hooks/names";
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
import { sayWaitsOn } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";
import { endsSoon, nameOfPart, nearWords, REQUEST_PARTS, requestPath, requestsPath, sayTimeLeft, STATUS } from "./words";
import { WithdrawDialog } from "./WithdrawDialog";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type List = ReturnType<typeof useRequests>;

/** What each part of the list is called, and what stands in it when there is nothing. */
const PARTS: Record<RequestPart, { emptyTitle: string; empty: string }> = {
  decide: { emptyTitle: "No requests to decide", empty: "Requests that need your approval appear here and in your Inbox." },
  asked: { emptyTitle: "No requests yet", empty: "Requests for approval made by you or your assistant appear here." },
  all: { emptyTitle: "No requests yet", empty: "Requests for approval appear here." },
};

function introOf(part: RequestPart, admin: boolean): string {
  if (part === "asked") return "Requests you made and their decisions.";
  if (part === "decide") return admin ? "Requests waiting for approval. You can approve or decline any of them." : "Requests waiting for approval that list you as an approver.";
  return admin ? "All requests and their decisions." : "Requests you made, and requests that list you as an approver.";
}

/** The filters that mean nothing in a part. They wait for the part they were set in. */
const UNUSED: Record<RequestPart, string[]> = { decide: ["status", "decided_by", "closed"], asked: ["by"], all: [] };

const readPart = (path: string): RequestPart | undefined => REQUEST_PARTS.find((p) => path.endsWith(`#${p}`));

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
  const assigned = useAssigned(part, list.query.data?.items ?? []);
  const open = (p: RequestPart) => {
    const at = requestsPath(p).split("#")[1];
    onNavigate(`/approvals${toAddress({ ...whole, page: 1, sort: null, view: null, flipped: [] })}${at ? `#${at}` : ""}`, { replace: true });
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Approvals" subtitle={introOf(part, admin)} />
      {tabs && (
        <Tabs value={part} onValueChange={(p) => open(p as RequestPart)}>
          <TabsList aria-label="Requests to show">
            {REQUEST_PARTS.map((p) => (
              <TabsTrigger key={p} value={p}>{nameOfPart(p)}{counts && <span className="font-normal text-muted-foreground">{sayCount(counts[p].all)}</span>}</TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      )}
      <ListPage
        {...list}
        within="bar"
        title={nameOfPart(part)}
        holds="The requests"
        nouns={["request", "requests"]}
        icon={Stamp}
        state={state}
        onState={(next) => onWhole({ ...next, filters: { ...waiting, ...next.filters } })}
        startSort={part === "decide" ? { key: "ends", dir: "asc" } : { key: "at", dir: "desc" }}
        nameLabel="Request"
        ranked={false}
        columns={[...columnsOf(part, list), assigned]}
        rowOf={(r) => rowOf(r, { part, list, typed: state.q.trim(), onNavigate, onWithdraw: setWithdraw })}
        filters={filtersOf(part, list)}
        searchLabel="Search requests"
        views={views}
        notes={<StillSet filters={waiting} list={list} onRemove={() => onWhole({ ...whole, filters: state.filters })} />}
        {...PARTS[part]}
      />
      {!list.load && list.total === 0 && <Instead part={part} list={list} searched={tabs && state.q.trim() !== ""} onOpen={open} onNavigate={onNavigate} />}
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
      Filters that do not apply to this tab: {set.map(say).join(", ")}.{" "}
      <Button type="button" variant="link" className="px-0" onClick={onRemove}>Remove</Button>
    </p>
  );
}

const wordFor = (filter: string, value: string): string | undefined => {
  if (filter === "status") return STATUS[value as keyof typeof STATUS]?.word;
  return { not_yet: "Not yet", nobody: "No one" }[value];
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
  return r.expires_at ? sayTimeLeft(r.expires_at) : "No deadline";
};

/** Who decided: a person, nobody when it was taken back or ran out, or not yet. */
function sayDecidedBy(r: RequestRow, nameOf: (email: string) => string): string {
  if (r.status === "pending") return "Not yet";
  if (!r.decided_by || r.status === "withdrawn" || r.status === "expired") return "No one";
  return r.decided_by === r.requested_by ? `${nameOf(r.decided_by)} (requester)` : nameOf(r.decided_by);
}

function columnsOf(part: RequestPart, { nameOf, query }: List): ListColumn<RequestRow>[] {
  const typeOf = (r: RequestRow) => query.data?.types.find((t) => t.type === r.type)?.label ?? "";
  const hidden: Record<RequestPart, string[]> = { decide: ["status", "decided_by", "closed", "agent"], asked: ["by", "ends", "agent"], all: ["ends", "agent", "closed"] };
  const closed = (r: RequestRow) => (r.closed_at ? sayWhen(new Date(r.closed_at)) : "Not yet");
  const columns: ListColumn<RequestRow>[] = [
    { id: "ends", label: "Expires in", text: sayEnds, cell: (r) => <Ends r={r} />, width: 104, order: "time" },
    { id: "at", label: "Requested", text: (r) => sayWhen(new Date(r.created_at)), width: 100, order: "time" },
    { id: "by", label: "Requested by", text: (r) => nameOf(r.requested_by), width: 150, order: "text" },
    { id: "status", label: "Status", text: (r) => STATUS[r.status].word, cell: status, width: 180, order: "text" },
    { id: "type", label: "Type", text: typeOf, width: 160, order: "text" },
    { id: "decided_by", label: "Decided by", text: (r) => sayDecidedBy(r, nameOf), width: 170, order: "text" },
    { id: "closed", label: "Closed", text: closed, width: 110, order: "time" },
    { id: "agent", label: "Requested with", text: (r) => (r.by_agent ? "An assistant" : "The portal"), width: 110 },
  ];
  return columns.map((c) => (hidden[part].includes(c.id) ? { ...c, hidden: true } : c));
}

/** Who each request that waits is waiting on (#3600). In "My requests" it tells the reader who has yet to answer them. */
function useAssigned(part: RequestPart, rows: RequestRow[]): ListColumn<RequestRow> {
  const me = useAuthStore((s) => s.user?.email ?? "");
  const names = useNames(rows.flatMap((r) => r.waits_on?.people ?? []));
  const text = ({ waits_on: on }: RequestRow) => {
    const said = on ? sayWaitsOn(on, me, (email) => names[email.toLowerCase()] ?? email) : "";
    return said.charAt(0).toUpperCase() + said.slice(1);
  };
  return { id: "assigned", label: "Assigned to", text, width: 150, hidden: part === "all" };
}

function filtersOf(part: RequestPart, { choices, query }: List): ListFilter[] {
  const means = (value: string) => query.data?.types.find((t) => t.type === value)?.means;
  const all: ListFilter[] = [
    { id: "type", label: "Type", options: choices("type").map((o) => ({ ...o, help: means(o.value) })) },
    { id: "status", label: "Status", options: choices("status", (v) => wordFor("status", v)).map((o) => ({ ...o, help: STATUS[o.value as keyof typeof STATUS]?.help })) },
    { id: "by", label: "Requested by", options: choices("by") },
    { id: "at", label: "When", kind: "days", options: choices("at") },
    { id: "decided_by", label: "Decided by", options: choices("decided_by", (v) => wordFor("decided_by", v)) },
    { id: "agent", label: "Requested with an assistant", kind: "only", options: choices("agent") },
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
function Instead({ part, list, searched, onOpen, onNavigate }: { part: RequestPart; list: List; searched: boolean; onOpen: (part: RequestPart) => void; onNavigate: Navigate }) {
  if (searched) return <Elsewhere part={part} found={list.query.data?.parts} onOpen={onOpen} />;
  return part === "decide" && list.all === 0 ? <DecidedLately onNavigate={onNavigate} onAll={() => onOpen("all")} /> : null;
}

/** Where else the same words find something, when they find nothing here. */
function Elsewhere({ part, found, onOpen }: { part: RequestPart; found?: Record<RequestPart, { total: number }>; onOpen: (part: RequestPart) => void }) {
  const others = (["decide", "asked", "all"] as const).filter((p) => p !== part && (found?.[p].total ?? 0) > 0);
  if (others.length === 0) return null;
  return (
    <p className="rounded-lg border bg-card px-4 py-3">
      This search has results in other tabs:{" "}
      {others.map((p) => <Button key={p} type="button" variant="link" className="mr-3 px-0" onClick={() => onOpen(p)}>{plural(found![p].total, "request")} in “{nameOfPart(p)}”</Button>)}
    </p>
  );
}

/** With nothing to decide, what was decided lately is what people look for next. */
function DecidedLately({ onNavigate, onAll }: { onNavigate: Navigate; onAll: () => void }) {
  const rows = useDecidedLately(true).data?.items ?? [];
  if (rows.length === 0) return null;
  return (
    <section aria-labelledby="decided-lately" className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1 rounded-lg border bg-card p-4">
      <h2 id="decided-lately" className="font-semibold">Decided in the last 7 days</h2>
      <ul className="w-full">{rows.map((r) => <Lately key={r.id} r={r} onNavigate={onNavigate} />)}</ul>
      <Button type="button" variant="link" className="px-0" onClick={onAll}>Show all requests</Button>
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
        <span className="text-xs text-muted-foreground">{asked} requested</span>
      </span>
      <span className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground">
        {status(r)}{r.status !== "expired" && ` by ${r.decided_by === r.requested_by ? `${decided} (requester)` : decided}`}, {r.closed_at && sayWhen(new Date(r.closed_at))}
      </span>
    </li>
  );
}
