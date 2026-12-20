import { useRef } from "react";
import { useTimeline, type TimelineEntry, type TimelineQuery } from "@/api/portal/hooks/projectTimeline";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useInfiniteScroll } from "@/hooks/useInfiniteScroll";
import { errorText } from "../projectFormat";
import { hasRuns, Labels, OpenLink, RunRow, Summary } from "./EntryParts";
import { lane } from "./timelineState";
import { byDay, dayLabel, timeLabel, whoLabel } from "./timelineWords";

interface Props {
  project: string;
  query: TimelineQuery;
  narrowed: boolean;
  phone: boolean;
  onNavigate: (path: string) => void;
  onClear: () => void;
}

// TimelineLog is every change newest first, under the day it was made (#3159).
// More are read as the reader scrolls.
export function TimelineLog({ project, query, narrowed, phone, onNavigate, onClear }: Props) {
  const { data, error, hasNextPage, fetchNextPage, isFetchingNextPage } = useTimeline(project, query);
  const host = useRef<HTMLDivElement>(null);
  useInfiniteScroll(host, { hasMore: !!hasNextPage, isLoading: isFetchingNextPage, onLoadMore: () => void fetchNextPage() });
  if (error) return <p className="text-sm text-destructive">{errorText(error, "the timeline could not be read")}</p>;
  if (!data) return <p className="text-sm text-muted-foreground">Loading…</p>;
  const entries = data.pages.flatMap((p) => p.entries);
  if (entries.length === 0) return <NothingHere narrowed={narrowed} onClear={onClear} />;
  const Day = phone ? DayCards : DayTable;
  return (
    <div ref={host} className="space-y-4">
      {byDay(entries).map((d) => (
        <section key={d.key} aria-label={dayLabel(d.at)} className="space-y-1.5">
          <h2 className="text-[15px] font-semibold">{dayLabel(d.at)}</h2>
          <Day entries={d.entries} project={project} sub={!!query.sub} onNavigate={onNavigate} />
        </section>
      ))}
      {hasNextPage && (
        <Button type="button" variant="ghost" size="sm" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          {isFetchingNextPage ? "Loading more…" : "Load more"}
        </Button>
      )}
    </div>
  );
}

/** NothingHere is a timeline whose filters leave nothing. */
export function NothingHere({ narrowed, onClear }: { narrowed: boolean; onClear: () => void }) {
  return (
    <div className="space-y-3 rounded-xl border bg-card p-4 text-sm">
      <p>{narrowed ? "No changes match these filters." : "No changes yet."}</p>
      {narrowed && (
        <Button type="button" variant="outline" size="sm" onClick={onClear}>
          Clear filters
        </Button>
      )}
    </div>
  );
}

interface DayProps {
  entries: TimelineEntry[];
  project: string;
  sub: boolean;
  onNavigate: (path: string) => void;
}

function What({ entry, project, sub, onNavigate }: { entry: TimelineEntry } & Omit<DayProps, "entries">) {
  return (
    <>
      {hasRuns(entry) ? <RunRow entry={entry} project={project} sub={sub} onNavigate={onNavigate} /> : <Summary entry={entry} />}{" "}
      <span className="inline-flex flex-wrap gap-1.5 empty:hidden">
        <Labels entry={entry} project={project} />
      </span>
      {entry.note && <div className="text-xs text-muted-foreground">{entry.note}</div>}
    </>
  );
}

const whenOf = (e: TimelineEntry) => (hasRuns(e) ? "All day" : timeLabel(e.at));

function DayTable({ entries, ...rest }: DayProps) {
  return (
    <div className="overflow-hidden rounded-xl border bg-card">
      <Table className="table-fixed">
        <TableHeader>
          <TableRow>
            <TableHead className="w-24">Time</TableHead>
            <TableHead className="w-28">Kind</TableHead>
            <TableHead>What</TableHead>
            <TableHead className="w-48">Who</TableHead>
            <TableHead className="w-32">
              <span className="sr-only">Link</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {entries.map((e) => (
            <TableRow key={e.id}>
              <TableCell className="align-top text-muted-foreground">{whenOf(e)}</TableCell>
              <TableCell className="align-top">
                <Badge variant="muted">{lane(e.kind).one}</Badge>
              </TableCell>
              <TableCell className="align-top break-words whitespace-normal">
                <What entry={e} {...rest} />
              </TableCell>
              <TableCell className="align-top break-words whitespace-normal">{whoLabel(e)}</TableCell>
              <TableCell className="align-top">
                <OpenLink entry={e} onNavigate={rest.onNavigate} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** DayCards is a day on a phone: the line, then when and by whom. */
function DayCards({ entries, ...rest }: DayProps) {
  return (
    <ul className="divide-y rounded-xl border bg-card text-sm">
      {entries.map((e) => (
        <li key={e.id} className="space-y-0.5 p-3 break-words">
          <What entry={e} {...rest} />
          <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
            <span>{[whenOf(e), whoLabel(e)].filter(Boolean).join(" · ")}</span>
            <OpenLink entry={e} onNavigate={rest.onNavigate} />
          </div>
        </li>
      ))}
    </ul>
  );
}
