import { useState } from "react";
import { Clock, TriangleAlert } from "lucide-react";

import { useEvent, useEvents, type EventRow } from "@/api/admin/hooks/events";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { openHere } from "@/components/ui/list-name";
import { formatTook } from "@/lib/chart";
import { formatUser } from "@/lib/formatUser";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayMomentInFull, sayWhen } from "@/lib/values";
import { CALLS, mid } from "@/pages/dashboard/address";
import { EventSheet } from "@/pages/dashboard/events/EventSheet";
import { NO_CALLS } from "@/pages/dashboard/mcp/shares";
import { Part } from "@/pages/dashboard/Numbers";

const NEWEST = 8;

function Outcome({ event: { result, reason_name } }: { event: EventRow }) {
  if (result === "worked") return null;
  const failed = result === "failed";
  const Icon = failed ? TriangleAlert : Clock;
  return (
    <span className="block wrap-anywhere">
      <span className={failed ? "font-medium text-destructive" : "font-medium"}><Icon aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{failed ? "Failed" : "Waited"}</span>{" "}
      {failed ? (reason_name ?? "The record does not say why.") : "for an approval"}
    </span>
  );
}

function Row({ event: e, who, href, onOpen }: { event: EventRow; who: string; href: string; onOpen: () => void }) {
  return (
    <li className="border-t first:border-t-0">
      <a href={href} onClick={openHere(onOpen)} className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 rounded-md px-1 py-2 outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring max-md:min-h-13">
        <span className="min-w-0">
          <span className="line-clamp-2 font-medium text-link wrap-anywhere">{e.purpose || "No purpose was given"}</span>
          <Outcome event={e} />
          <span className="block truncate text-muted-foreground">{who}</span>
        </span>
        <span className="text-right text-xs text-muted-foreground"><time dateTime={e.at} title={sayMomentInFull(new Date(e.at))} className="block">{sayWhen(new Date(e.at))}</time>{formatTook(e.took_ms)}</span>
      </a>
    </li>
  );
}

/** The newest calls of one tool. Each opens here, and closing it leads back to its row. */
export function RecentCalls({ tool, at, period, calls, failed, currentPath, onNavigate, allPath }: {
  tool: string;
  at: string;
  period: string;
  /** Of this time. */
  calls: number;
  failed: number;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
  allPath: (filters?: { st: string }) => string;
}) {
  const [of, setOf] = useState<"all" | "failed">("all");
  const only = of === "failed" ? { st: ["failed"] } : undefined;
  const state: ListState = { ...EMPTY_LIST, filters: { at: [at], tool: [tool], event: CALLS, ...only } };
  const [, , open] = useListAddress(currentPath, onNavigate);
  const list = useEvents(state, { perPage: NEWEST, grows: false });
  const one = useEvent({ state, open, list });
  const who = (person: string) => (person.includes("@") ? list.nameOf(person) : formatUser(person) || "Not known");
  const shown = list.rows.length;
  return (
    <Part title="Recent calls" sub={shown > 1 ? `The newest ${sayCount(shown)}, ${mid(period)}` : `Newest first, ${mid(period)}`} loading={list.load === "loading"} failed={list.load === "failed"} onRetry={list.onAgain}>
      {calls === 0 ? <p className="text-muted-foreground">{NO_CALLS}</p> : (
        <>
          <ShowAs label="Which calls" value={of} onChange={setOf} options={[{ value: "all", label: "All" }, { value: "failed", label: `${sayCount(failed)} failed` }]} />
          {shown === 0 && <p className="text-muted-foreground">No call failed in this time.</p>}
          <ul aria-label={plural(shown, "call")}>{list.rows.map((e) => <Row key={e.id} event={e} who={who(e.person)} href={open.href(e.id)} onOpen={() => open.onOpen(e.id)} />)}</ul>
          <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => onNavigate(allPath(only && { st: "failed" }))}>{only ? "All failed calls of this tool" : "All calls of this tool"}</Button>
        </>
      )}
      {open.id && <EventSheet {...one} onNavigate={onNavigate} />}
    </Part>
  );
}
