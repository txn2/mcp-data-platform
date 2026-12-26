import type { ScannedConnection } from "@/api/admin/hooks/catalogScans";
import { Status } from "@/components/ui/status";
import { short } from "../words";
import { RESULTS, sayWhy } from "./words";

const LONG = 300;

/** How the last scan went, with the reason under it. */
export function ResultMark({ of, never }: { of: ScannedConnection; never: boolean }) {
  if (of.scanning) return <Status word={of.scanning === "waiting" ? "Waiting to be scanned" : "Scanning…"} tone={of.scanning === "waiting" ? "wait" : "go"} />;
  const { word, tone } = RESULTS[of.result];
  const why = sayWhy(of, never);
  return (
    <span className="block min-w-0">
      <Status word={word} tone={tone} />
      {why && <span title={short(why, LONG)} className="line-clamp-2 text-xs whitespace-normal text-muted-foreground wrap-anywhere">{short(why, LONG)}</span>}
    </span>
  );
}
