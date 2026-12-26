import { useCallback, useState } from "react";

import type { WaitingEntry, WaitingKind } from "@/api/portal/hooks/waiting";
import { waitingId } from "@/lib/waiting";
import type { Done } from "./useAnswer";

/**
 * The rows as they were, with what the server says now: one that is answered,
 * or that somebody writes in, keeps its place. Another kind than the one asked
 * for was not looked at. What is new comes first.
 */
export function mergeRows(rows: WaitingEntry[], now: WaitingEntry[], keeps: (id: string) => boolean, kind: WaitingKind | ""): WaitingEntry[] {
  const fresh = new Map(now.map((e) => [waitingId(e), e]));
  const had = new Set(rows.map(waitingId));
  const stay = rows
    .filter((e) => fresh.has(waitingId(e)) || keeps(waitingId(e)) || (kind !== "" && e.kind !== kind))
    // What stands in an answered row is what was answered.
    .map((e) => (keeps(waitingId(e)) ? e : fresh.get(waitingId(e)) ?? e));
  const more = now.filter((e) => !had.has(waitingId(e)));
  const newest = rows[0]?.since ?? "";
  return [...more.filter((e) => e.since > newest), ...stay, ...more.filter((e) => e.since <= newest)];
}

/** What is on the screen: rows do not move or go while somebody works in the list. */
export function useRows(now: WaitingEntry[] | undefined, kind: WaitingKind | "") {
  const [rows, setRows] = useState<WaitingEntry[]>([]);
  const [read, setRead] = useState<WaitingEntry[] | undefined>();
  const [done, setDone] = useState<Record<string, Done>>({});
  const [held, setHeld] = useState<ReadonlySet<string>>(new Set());
  if (now && now !== read) {
    setRead(now);
    setRows(mergeRows(rows, now, (id) => id in done || held.has(id), kind));
  }
  const onDone = useCallback((id: string, d: Done | null) => setDone(({ [id]: _, ...rest }) => (d ? { ...rest, [id]: d } : rest)), []);
  const onHold = useCallback((id: string, holds: boolean) => setHeld((was) => {
    const next = new Set(was);
    if (holds) next.add(id);
    else next.delete(id);
    return next;
  }), []);
  const onRemove = useCallback((id: string) => {
    setRows((all) => all.filter((e) => waitingId(e) !== id));
    onDone(id, null);
  }, [onDone]);
  return { rows: kind ? rows.filter((e) => e.kind === kind) : rows, done, onDone, onHold, onRemove };
}
