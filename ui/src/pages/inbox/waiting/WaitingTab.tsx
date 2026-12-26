import { useEffect, useRef, useState } from "react";
import { Inbox } from "lucide-react";

import { useConversationsChanged } from "@/api/portal/hooks/conversations";
import { useNames } from "@/api/portal/hooks/names";
import type { RequestPage } from "@/api/portal/hooks/requests";
import { useWaiting, type WaitingEntry, type WaitingKind } from "@/api/portal/hooks/waiting";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { sayMissing, WAITING_KINDS, waitingFrom, waitingId } from "@/lib/waiting";
import { sayCount } from "@/lib/values";
import { Chips } from "../Chips";
import { Card } from "./Card";
import type { Done } from "./useAnswer";
import { useRows } from "./useRows";

const PAGE = 50;
/** The most the server gives at once. What is left shows as the first are answered. */
const MOST = 200;

/** Everybody a row names. */
const peopleOf = (e: WaitingEntry) => [waitingFrom(e), e.conversation?.reply?.by, ...(e.conversation?.sign_off?.missing ?? []), ...(e.kind === "approval" ? ((e.record as RequestPage["request"]).approvers ?? []) : [])];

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

/** What waits, which kind and how much of it is shown, and what became of the rows answered here. */
function useWaitingList() {
  const [kind, setKind] = useState<WaitingKind | "">("");
  const [limit, setLimit] = useState(PAGE);
  const read = useWaiting(limit, kind);
  const { data, isPlaceholderData: old } = read;
  const { rows, done, onDone, ...act } = useRows(old ? undefined : data?.data, kind);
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
  const more = { shown: Math.min(limit, total), total, busy: old && read.isFetching, onMore: () => setLimit(Math.min(MOST, limit + PAGE)) };
  return { read, data, rows, done, kind, choose, total, more, act: { ...act, onDone: settle } };
}

/** Everything that waits for the reader, answered where it stands (#3306). */
export function WaitingTab({ open, onConversation, onNavigate }: { /** The row a link from elsewhere leads to. */ open: string; onConversation: (id: string) => void; onNavigate: (path: string) => void }) {
  const { read, data, rows, done, kind, choose, total, more, act } = useWaitingList();
  const names = useNames(rows.flatMap(peopleOf));
  useOpened(open, rows.length > 0);
  if (!data) return read.isError ? <NotLoaded what="What waits for you" still="Nothing was decided or lost." onRetry={() => void read.refetch()} /> : <Loading label="Loading what waits for you"><LoadingRows rows={5} /></Loading>;

  const nameOf = (email: string) => names[email.toLowerCase()] ?? email;
  const missing = data.unavailable;
  const none = total === 0 && rows.every((e) => waitingId(e) in done);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <Kinds kinds={data.kinds} total={data.total} value={kind} onChange={choose} />
      {missing.length > 0 && <Partly missing={missing} busy={read.isFetching} onAgain={() => void read.refetch()} />}
      {none && <Nothing after={rows.length > 0} partly={missing.length > 0} />}
      <ul aria-label="Waiting for you" className="grid grid-cols-[minmax(0,1fr)] gap-2.5 empty:hidden">
        {rows.map((e) => <Card key={waitingId(e)} entry={e} done={done[waitingId(e)]} {...{ nameOf, onConversation, onNavigate }} {...act} />)}
      </ul>
      <More {...more} />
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
    <Note tone="warn" title={`${sayMissing(missing)} did not load.`}>
      There may be more than you see here. <Button type="button" variant="link" busy={busy && "Trying…"} onClick={onAgain}>Try again</Button>
    </Note>
  );
}

/** Nobody waits: from the start, or once everything here is answered. */
function Nothing({ after, partly }: { after: boolean; partly: boolean }) {
  if (after) return <p role="status"><b className="font-semibold">All done.</b> You have no open requests.</p>;
  if (partly) return null;
  return <Say icon={Inbox} title="Nothing waits for you">When someone needs your answer, it appears here, and you are told.</Say>;
}

function More({ shown, total, busy, onMore }: { shown: number; total: number; busy: boolean; onMore: () => void }) {
  if (total <= shown) return null;
  if (shown >= MOST) return <p className="text-muted-foreground">These are the newest {sayCount(MOST)} of {sayCount(total)}. The others follow as you answer these.</p>;
  return (
    <div className="flex items-center gap-2.5">
      <Button type="button" variant="outline" busy={busy && "Loading…"} onClick={onMore}>Show {Math.min(PAGE, total - shown)} more</Button>
      <span className="text-xs text-muted-foreground">{sayCount(shown)} of {sayCount(total)}</span>
    </div>
  );
}
