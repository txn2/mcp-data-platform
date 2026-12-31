import { useEffect, useMemo, useRef, useState } from "react";
import { Inbox } from "lucide-react";

import { useConversationsChanged } from "@/api/portal/hooks/conversations";
import { useNames } from "@/api/portal/hooks/names";
import type { RequestPage } from "@/api/portal/hooks/requests";
import { useWaiting, type WaitingEntry, type WaitingKind, type WaitingResult } from "@/api/portal/hooks/waiting";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { compareNames, compareOrdinal } from "@/lib/sortByName";
import { sayMissing, WAITING_KINDS, waitingFrom, waitingId } from "@/lib/waiting";
import { sayCount } from "@/lib/values";
import { Chips } from "../Chips";
import { Card } from "./Card";
import { Queue } from "./Queue";
import type { Done } from "./useAnswer";
import { useRows } from "./useRows";

const PAGE = 50;
/** The most the server gives at once. What is left shows as the first are answered. */
const MOST = 200;

const holdersOf = ({ waits_on: on }: WaitingEntry) => [...(on?.people ?? []), on?.by];
const approversOf = (e: WaitingEntry) => (e.kind === "approval" ? (e.record as RequestPage["request"]).approvers : undefined) ?? [];

/** Everybody a row names. */
const peopleOf = (e: WaitingEntry) => [waitingFrom(e), e.conversation?.reply?.by, ...(e.conversation?.sign_off?.missing ?? []), ...holdersOf(e), ...approversOf(e)];

/** Brings the row an address names into view, with the cursor on it. */
function useOpened(open: string, ready: boolean) {
  const gone = useRef("");
  useEffect(() => {
    if (!open || !ready || gone.current === open) return;
    const row = document.getElementById(open);
    if (!row) return;
    gone.current = open;
    row.scrollIntoView({ block: "center" });
    row.querySelector<HTMLElement>("h2")?.focus({ preventScroll: true });
  }, [open, ready]);
}

/** Everything on the page, newest first: what waits on the reader, and on anyone of a group they are in (#3600). */
const everything = ({ data, queues = [] }: WaitingResult) => [...data, ...queues.flatMap((q) => q.data)].sort((a, b) => compareOrdinal(b.since, a.since));

const queueOf = (e: WaitingEntry) => e.waits_on?.queue ?? "";

/** What waits, which kind and how much of it is shown, and what became of the rows answered here. */
function useWaitingList() {
  const [kind, setKind] = useState<WaitingKind | "">("");
  const [limit, setLimit] = useState(PAGE);
  const read = useWaiting(limit, kind);
  const { data, isPlaceholderData: old } = read;
  const all = useMemo(() => data && everything(data), [data]);
  const { rows, done, onDone, ...act } = useRows(old ? undefined : all, kind);
  const changed = useConversationsChanged();
  const settle = (id: string, d: Done | null) => {
    onDone(id, d);
    if (d) return;
    // It was taken back, so it waits again, here and in the numbers.
    changed();
    void read.refetch();
  };
  const choose = (next: string) => {
    setKind(next as WaitingKind | "");
    setLimit(PAGE);
  };
  const total = (kind ? data?.kinds?.[kind] : data?.total) ?? 0;
  const moreOf = (of: number) => ({ shown: Math.min(limit, of), total: of, busy: old && read.isFetching, onMore: () => setLimit(Math.min(MOST, limit + PAGE)) });
  return { read, data, rows, done, kind, choose, total, moreOf, act: { ...act, onDone: settle } };
}

/** The queues, one that is answered to its last row included, so that the answers stay on the screen. */
function queuesOf(rows: WaitingEntry[], { queues = [] }: WaitingResult) {
  const names = [...new Set([...queues.map((q) => q.name), ...rows.map(queueOf)])].filter(Boolean).sort(compareNames);
  return names.map((name) => ({ name, total: queues.find((q) => q.name === name)?.total ?? 0, rows: rows.filter((e) => queueOf(e) === name) }));
}

/** The choices, and requests as the cards they are drawn as. */
const WaitingForThem = () => (
  <Loading label="Loading requests">
    <div className="grid gap-2.5">
      <Skeleton className="h-8 w-60" />
      {[0, 1, 2].map((i) => <div key={i} className="grid h-32 content-start gap-3 rounded-lg border bg-card p-3.5"><Skeleton className="h-3 w-2/5" /><Skeleton className="h-2.5 w-3/5" /><Skeleton className="mt-2 h-8 w-44" /></div>)}
    </div>
  </Loading>
);

/** Everything that waits for the reader, answered where it stands (#3306). */
export function WaitingTab({ open, onConversation, onNavigate }: { /** The row a link from elsewhere leads to. */ open: string; onConversation: (id: string) => void; onNavigate: (path: string) => void }) {
  const { read, data, rows, done, kind, choose, total, moreOf, act } = useWaitingList();
  const names = useNames(rows.flatMap(peopleOf));
  useOpened(open, rows.length > 0);
  if (!data) return read.isError ? <NotLoaded what="Requests" still="Your requests are not affected. Try again in a moment." onRetry={() => void read.refetch()} /> : <WaitingForThem />;

  const nameOf = (email: string) => names[email.toLowerCase()] ?? email;
  const missing = data.unavailable;
  const mine = rows.filter((e) => !queueOf(e));
  const none = total === 0 && mine.every((e) => waitingId(e) in done);
  const cards = (of: WaitingEntry[]) => of.map((e) => <Card key={waitingId(e)} entry={e} done={done[waitingId(e)]} {...{ nameOf, onConversation, onNavigate }} {...act} />);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <Kinds kinds={data.kinds} total={data.total} value={kind} onChange={choose} />
      {missing.length > 0 && <Partly missing={missing} busy={read.isFetching} onAgain={() => void read.refetch()} />}
      {none && <Nothing after={mine.length > 0} partly={missing.length > 0} />}
      <ul aria-label="Waiting for you" className="grid grid-cols-[minmax(0,1fr)] gap-2.5 empty:hidden">
        {cards(mine)}
      </ul>
      <More {...moreOf(total)} />
      {queuesOf(rows, data).map((q) => <Queue key={q.name} name={q.name} total={q.total} open={q.rows.some((e) => waitingId(e) === open)} more={<More {...moreOf(q.total)} />}>{cards(q.rows)}</Queue>)}
    </div>
  );
}

const ORDER = Object.keys(WAITING_KINDS) as WaitingKind[];
const FEW = 3;

/** Offered once there is something to tell apart. */
function Kinds({ kinds = {}, total, value, onChange }: { kinds?: Partial<Record<WaitingKind, number>>; total: number; value: string; onChange: (value: string) => void }) {
  const held = ORDER.filter((k) => kinds[k] || k === value);
  if (value === "" && (held.length < 2 || total <= FEW)) return null;
  return <Chips label="Show" value={value} onChange={onChange} chips={[{ value: "", label: "All", count: total }, ...held.map((k) => ({ value: k, label: WAITING_KINDS[k].many, count: kinds[k] ?? 0 }))]} />;
}

function Partly({ missing, busy, onAgain }: { missing: WaitingKind[]; busy: boolean; onAgain: () => void }) {
  return (
    <Note tone="warn" title={`${sayMissing(missing)} could not be loaded.`}>
      This list may be incomplete. <Button type="button" variant="link" busy={busy && "Trying…"} onClick={onAgain}>Try again</Button>
    </Note>
  );
}

/** Nothing waits on the reader: from the start, or once everything here is answered. */
function Nothing({ after, partly }: { after: boolean; partly: boolean }) {
  if (after) return <p role="status"><b className="font-semibold">No more requests.</b> New requests appear here.</p>;
  if (partly) return null;
  return <Say icon={Inbox} title="Nothing is waiting for you">Requests that need your answer appear here.</Say>;
}

function More({ shown, total, busy, onMore }: { shown: number; total: number; busy: boolean; onMore: () => void }) {
  if (total <= shown) return null;
  if (shown >= MOST) return <p className="text-muted-foreground">Showing the latest {sayCount(MOST)} of {sayCount(total)}.</p>;
  return (
    <div className="flex items-center gap-2.5">
      <Button type="button" variant="outline" busy={busy && "Loading…"} onClick={onMore}>Show {Math.min(PAGE, total - shown)} more</Button>
      <span className="text-xs text-muted-foreground">{sayCount(shown)} of {sayCount(total)}</span>
    </div>
  );
}
