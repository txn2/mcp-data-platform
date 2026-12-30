import { useEffect, useRef, useState } from "react";

import { useReportEntries, type Behind, type LogReport, type ReportAsked } from "@/api/portal/hooks/logReport";
import { sayEntries } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { EntryTable } from "../logs/EntryTable";
import { ShowMore } from "../logs/LoggedCard";
import { PartCard } from "../parts";
import type { Navigate } from "../words";

const FIRST = 50;

/** "Sarah Chen, Build" */
function nameOf({ lines, columns_found }: LogReport, { row, column }: Behind): string {
  const named = [row !== undefined && lines.find((l) => l.key === row)?.label, column !== undefined && columns_found.find((c) => c.key === column)?.label].filter(Boolean);
  return named.length > 0 ? named.join(", ") : "All";
}

interface Props {
  report: LogReport;
  asked: ReportAsked;
  behind: Behind;
  onClose: () => void;
  onNavigate: Navigate;
}

/** The entries that one figure of a report counts, under it. */
export function BehindCard({ report, asked, behind, onClose, onNavigate }: Props) {
  const [limit, setLimit] = useState(FIRST);
  const box = useRef<HTMLDivElement>(null);
  const { data, isError, isPlaceholderData, refetch } = useReportEntries(asked, behind, limit);
  // A long report ends below the screen, and so would what was just opened.
  // Chrome answers a scroll with a promise, which an effect may not return.
  useEffect(() => { void box.current?.scrollIntoView?.({ block: "nearest" }); }, []);
  return (
    <div ref={box}>
      <PartCard title={nameOf(report, behind)} said={data && sayEntries(data.total)} side={<Button type="button" variant="ghost" onClick={onClose}>Close</Button>}>
        {data && <EntryTable entries={data.entries} columns={["day", "person", "on"]} onNavigate={onNavigate} />}
        {!data && (isError ? <NotLoaded small what="The entries" onRetry={() => void refetch()} /> : <Loading label="Loading the entries" />)}
        {data && <ShowMore left={data.total - data.entries.length} busy={isPlaceholderData} onMore={() => setLimit(limit + FIRST)} />}
      </PartCard>
    </div>
  );
}
