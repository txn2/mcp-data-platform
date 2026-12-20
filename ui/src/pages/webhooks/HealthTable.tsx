import type { WebhookSourceHealth } from "@/api/admin/types";
import { relativeTime } from "@/components/provenance/parts";
import { AttributeCells, AttributeHeads } from "@/components/attributes/ListedAttributes";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { HEALTH_HINTS, HEALTH_LABELS, HEALTH_VARIANTS } from "./webhookOverview";

/** HealthTable is the sources table drawn from each source's health alone
 * (#3098), while the counts and the series load. */
export function HealthTable({ sources, onOpen }: { sources: WebhookSourceHealth[]; onOpen: (name: string) => void }) {
  return (
    <div className="rounded-md border" data-testid="health-table">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Source</TableHead>
            <AttributeHeads className="text-foreground" />
            <TableHead>Health</TableHead>
            <TableHead>Last event</TableHead>
            <TableHead>Failing</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {sources.map((s) => (
            <TableRow key={s.name} className="cursor-pointer" onClick={() => onOpen(s.name)}>
              <TableCell className="font-medium">{s.name}</TableCell>
              <AttributeCells id={s.name} />
              <TableCell>
                <Badge variant={HEALTH_VARIANTS[s.health]} title={HEALTH_HINTS[s.health]}>
                  {HEALTH_LABELS[s.health]}
                </Badge>
              </TableCell>
              <TableCell className="whitespace-nowrap text-sm">
                {s.last_event_at ? (
                  <span title={new Date(s.last_event_at).toLocaleString()}>{relativeTime(s.last_event_at)}</span>
                ) : (
                  <span className="text-muted-foreground">Never</span>
                )}
              </TableCell>
              <TableCell className="tabular-nums">{s.failing}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
