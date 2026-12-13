import { useState } from "react";
import { useReplicaTraffic, type TrafficRange } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { RANGES, count, ms } from "@/pages/sites/SiteTraffic";

/**
 * slowest names the replica whose p95 is at least twice the median of the
 * others', or "" when none stands out.
 */
export function slowest(replicas: { instance: string; p95_ms: number }[]): string {
  if (replicas.length < 2) return "";
  const sorted = [...replicas].sort((a, b) => b.p95_ms - a.p95_ms);
  const rest = sorted.slice(1).map((r) => r.p95_ms).sort((a, b) => a - b);
  const median = rest[Math.floor(rest.length / 2)] ?? 0;
  return median > 0 && sorted[0]!.p95_ms >= 2 * median ? sorted[0]!.instance : "";
}

type Traffic = NonNullable<ReturnType<typeof useReplicaTraffic>["data"]>;

// ReplicaTrafficCard is each replica's site traffic across every site
// (#2647), on the Dashboard's Health tab with the platform's other health
// figures (#3046): a slow replica is slow for every site it serves. It reads
// what the platform records itself, so it needs no metrics backend.
export function ReplicaTrafficCard({ onNavigate }: { onNavigate?: (path: string) => void }) {
  const [range, setRange] = useState<TrafficRange>("24h");
  const { data, error, isLoading } = useReplicaTraffic(range, true);
  return (
    <SectionCard title="Site traffic by replica" action={<SegmentedControl label="Range" value={range} onChange={setRange} options={RANGES} />}>
      {isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {error && <p className="text-sm text-destructive">{error.message}</p>}
      {data && !data.recording && <NotRecording onNavigate={onNavigate} />}
      {data && data.recording && data.replicas.length === 0 && <p className="text-sm text-muted-foreground">No replica has answered a site request in this range.</p>}
      {data && data.replicas.length > 0 && <Replicas replicas={data.replicas} />}
    </SectionCard>
  );
}

function NotRecording({ onNavigate }: { onNavigate?: (path: string) => void }) {
  return (
    <p className="text-sm text-muted-foreground">
      Site traffic is not being recorded. Turn it on under{" "}
      <a
        href="/portal/admin/settings/sites"
        className="text-primary hover:underline"
        onClick={(e) => {
          if (!onNavigate || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          e.preventDefault();
          onNavigate("/admin/settings/sites");
        }}
      >
        Settings &gt; Sites
      </a>
      .
    </p>
  );
}

function Replicas({ replicas }: { replicas: Traffic["replicas"] }) {
  const slow = slowest(replicas);
  return (
    <>
      <div data-testid="replicas">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Replica</TableHead>
              <TableHead className="text-right">Requests</TableHead>
              <TableHead className="text-right">5xx</TableHead>
              <TableHead className="text-right">p50</TableHead>
              <TableHead className="text-right">p95</TableHead>
              <TableHead className="text-right">p99</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {replicas.map((r) => (
              <TableRow key={r.instance}>
                <TableCell className="font-mono text-xs">
                  {r.instance}
                  {r.instance === slow && (
                    <Badge variant="warning" className="ml-2">
                      Slowest
                    </Badge>
                  )}
                </TableCell>
                <TableCell className="text-right tabular-nums">{count(r.requests)}</TableCell>
                <TableCell className="text-right tabular-nums">{count(r.classes["5xx"])}</TableCell>
                <TableCell className="text-right tabular-nums">{ms(r.p50_ms)}</TableCell>
                <TableCell className="text-right tabular-nums">{ms(r.p95_ms)}</TableCell>
                <TableCell className="text-right tabular-nums">{ms(r.p99_ms)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p className="mt-2 text-xs text-muted-foreground">Requests to sites, across every site. MCP and API gateway calls are not counted.</p>
    </>
  );
}
