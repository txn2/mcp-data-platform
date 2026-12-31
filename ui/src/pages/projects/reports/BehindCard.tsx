import { useEffect, useRef, useState } from "react";

import { useReportEntries, useReportItems, type Behind, type LogReport, type ReportAsked } from "@/api/portal/hooks/logReport";
import { sayEntries } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { EntryTable } from "../logs/EntryTable";
import { ShowMore } from "../logs/LoggedCard";
import { PartCard } from "../parts";
import type { Navigate } from "../words";
import { ItemTable } from "./ItemTable";
import { WORK_ITEMS } from "./reportAddress";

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

/** The entries or work items that one figure of a report counts, under it. */
export function BehindCard(props: Props) {
  const box = useRef<HTMLDivElement>(null);
  // A long report ends below the screen, and so would what was just opened.
  // Chrome answers a scroll with a promise, which an effect may not return.
  useEffect(() => { void box.current?.scrollIntoView?.({ block: "nearest" }); }, []);
  return <div ref={box}>{props.asked.log === WORK_ITEMS ? <Items {...props} /> : <Entries {...props} />}</div>;
}

function Items({ report, asked, behind, onClose, onNavigate }: Props) {
  const [limit, setLimit] = useState(FIRST);
  const { data, isError, isPlaceholderData, refetch } = useReportItems(asked, behind, limit);
  return (
    <PartCard title={nameOf(report, behind)} said={data && plural(data.total, "work item")} side={<Button type="button" variant="ghost" onClick={onClose}>Close</Button>}>
      {data && <ItemTable items={data.items} onNavigate={onNavigate} />}
      {!data && (isError ? <NotLoaded small what="The work items" onRetry={() => void refetch()} /> : <Loading label="Loading the work items" />)}
      {data && <ShowMore left={data.total - data.items.length} busy={isPlaceholderData} onMore={() => setLimit(limit + FIRST)} />}
    </PartCard>
  );
}

function Entries({ report, asked, behind, onClose, onNavigate }: Props) {
  const [limit, setLimit] = useState(FIRST);
  const { data, isError, isPlaceholderData, refetch } = useReportEntries(asked, behind, limit);
  return (
      <PartCard title={nameOf(report, behind)} said={data && sayEntries(data.total)} side={<Button type="button" variant="ghost" onClick={onClose}>Close</Button>}>
        {data && <EntryTable entries={data.entries} columns={["day", "person", "on"]} onNavigate={onNavigate} />}
        {!data && (isError ? <NotLoaded small what="The entries" onRetry={() => void refetch()} /> : <Loading label="Loading the entries" />)}
        {data && <ShowMore left={data.total - data.entries.length} busy={isPlaceholderData} onMore={() => setLimit(limit + FIRST)} />}
      </PartCard>
  );
}
