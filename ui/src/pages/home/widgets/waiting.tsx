import { useMemo } from "react";

import { useNames } from "@/api/portal/hooks/names";
import { useWaiting, type WaitingEntry, type WaitingKind, type WaitingResult } from "@/api/portal/hooks/waiting";
import { sayMissing, sayWhyItWaits, WAITING_KINDS, waitingFrom, waitingId, waitingName, waitingPath } from "@/lib/waiting";
import { Nothing, PartLink, Row, Rows } from "../Part";
import type { Widget } from "./contract";

const INBOX = "/feedback#waiting";
const ALL = Object.keys(WAITING_KINDS).length;

/**
 * The kinds to list. A widget saved before insights left the Inbox (#3600) can
 * name them: they are passed over, and one that named nothing else lists all.
 */
export function chosenKinds(saved: string[]): WaitingKind[] {
  const known = saved.filter((k): k is WaitingKind => k in WAITING_KINDS);
  return known.length > 0 ? known : (Object.keys(WAITING_KINDS) as WaitingKind[]);
}

interface Waits {
  entries: WaitingEntry[];
  total: number;
  /** The chosen kinds that could not be read. */
  missing: WaitingKind[];
}

/** What waits of the chosen kinds. An answer for one kind counts every kind, so it is counted here. */
function waitsOf({ data, total, kinds: counts, unavailable }: WaitingResult, chosen: WaitingKind[]): Waits {
  if (chosen.length !== 1) return { entries: data, total, missing: unavailable };
  return { entries: data, total: counts?.[chosen[0]!] ?? 0, missing: unavailable.filter((k) => chosen.includes(k)) };
}

/** What needs an answer from the reader (#3305, #3655), with the rest in the Inbox. */
export const waiting: Widget<Waits> = {
  useRead: ({ kinds, n }, on) => {
    const chosen = chosenKinds(kinds as string[]);
    const { data, isError, refetch } = useWaiting(Number(n), chosen.length === ALL ? "" : chosen, on);
    const key = chosen.join();
    const waits = useMemo(() => data && waitsOf(data, key.split(",") as WaitingKind[]), [data, key]);
    return { data: waits, isError, refetch } as ReturnType<Widget<Waits>["useRead"]>;
  },
  // A kind that could not be read is said, so the widget is not empty.
  count: ({ entries, missing }) => entries.length + missing.length,
  total: ({ total }) => total,
  link: { label: "Open Inbox", to: INBOX },
  none: "Nothing is waiting for you.",
  still: "Your Inbox is still available.",
  Show: ({ data: { entries, total, missing }, onNavigate }) => {
    const names = useNames(entries.map(waitingFrom));
    const rest = total - entries.length;
    return (
      <>
        {entries.length > 0 && (
          <Rows>
            {entries.map((e) => {
              const from = waitingFrom(e);
              const { one, icon } = WAITING_KINDS[e.kind];
              return <Row key={waitingId(e)} icon={icon} name={waitingName(e)} line={`${one} · ${sayWhyItWaits(e, names[from.toLowerCase()] ?? (from || "Someone"))}`} at={e.since} to={waitingPath(e)} onNavigate={onNavigate} />;
            })}
          </Rows>
        )}
        {missing.length > 0 && <Nothing>{sayMissing(missing)} could not be loaded. Open your Inbox to see everything.</Nothing>}
        {rest > 0 && <PartLink to={INBOX} onNavigate={onNavigate}>{rest} more in your Inbox</PartLink>}
      </>
    );
  },
};
