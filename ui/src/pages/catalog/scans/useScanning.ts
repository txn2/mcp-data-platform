import { useEffect, useRef } from "react";

import { useStartScan, type ScannedConnection, type ScanStanding, type useScans } from "@/api/admin/hooks/catalogScans";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { quoted } from "../words";
import { sayScanned } from "./words";
import { messageOf } from "@/pages/knowledge/parts/sending";

/** What is said when a scan of everything has ended, from the page of the list and its counts. */
function sayAll(total: number, counts: { value: string; count: number }[]): string {
  const of = (result: string) => counts.find((c) => c.value === result)?.count ?? 0;
  const [failed, partly] = [of("failed"), of("partly")];
  return [`All ${plural(total, "connection")} are scanned.`, failed > 0 && `${plural(failed, "connection")} failed.`, partly > 0 && `${partly} ${partly === 1 ? "was" : "were"} only partly read.`].filter(Boolean).join(" ");
}

/** Says how a scan ended that was seen running here. */
function useEnds(list: ReturnType<typeof useScans>) {
  const { data } = list.query;
  const before = useRef<{ running: NonNullable<ScanStanding["running"]>; ids: string[] } | null>(null);
  useEffect(() => {
    if (!data) return;
    if (data.running) {
      before.current = { running: data.running, ids: data.items.filter((r) => r.scanning).map((r) => r.id) };
      return;
    }
    const was = before.current;
    before.current = null;
    if (!was) return;
    if (was.running.everything) toast({ text: sayAll(data.all, data.filters.result ?? []) });
    else for (const row of data.items.filter((r) => was.ids.includes(r.id)).slice(0, 1)) toast({ text: sayScanned(quoted(row.connection), row) });
  }, [data]);
}

/** Starts scans, and says when they have ended. */
export function useScanning(list: ReturnType<typeof useScans>) {
  const start = useStartScan();
  useEnds(list);
  return {
    start: (one: ScannedConnection | null) => start.mutate(one),
    /** The last start did not work: what was to be scanned, and why. */
    failed: start.isError ? { one: start.variables, why: messageOf(start.error) } : null,
    starting: start.isPending,
    running: list.query.data?.running,
  };
}

export type Scanning = ReturnType<typeof useScanning>;
