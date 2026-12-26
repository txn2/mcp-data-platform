import { useState } from "react";

import { usePostReports, type Post, type PostReport } from "@/api/admin/hooks/platformFeedback";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Part } from "@/pages/knowledge/parts/ThingPage";
import type { Go } from "../words";

const FIRST = 5;
const EACH = 20;
const FEW_CALLS = 3;

/** An agent names a call as mcp:call:<id>. */
const eventOf = (call: string) => /^mcp:call:(.+)$/.exec(call)?.[1];

function Calls({ calls, go }: { calls: string[]; go: Go }) {
  const [all, setAll] = useState(false);
  if (calls.length === 0) return <span className="text-muted-foreground">None named</span>;
  const more = calls.length - FEW_CALLS;
  return (
    <span className="flex flex-wrap items-center gap-x-3">
      {(all ? calls : calls.slice(0, FEW_CALLS)).map((call, i) => {
        const event = eventOf(call);
        const name = calls.length === 1 ? "The call" : `Call ${i + 1}`;
        return event ? <InnerLink key={i} to={`/admin/audit/events?${new URLSearchParams({ open: event })}`} go={go}>{name}</InnerLink> : <span key={i} className="wrap-anywhere">{call}</span>;
      })}
      {more > 0 && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `${more} more`}</Button>}
    </span>
  );
}

interface RowsProps {
  reports: PostReport[];
  go: Go;
}

function Rows({ reports, go }: RowsProps) {
  const phone = useIsMobile();
  if (phone) {
    return (
      <ul>
        {reports.map((r, i) => (
          <li key={i} className="grid gap-0.5 border-b py-2 last:border-b-0">
            <span className="flex flex-wrap items-baseline gap-x-2"><b className="font-semibold wrap-anywhere">{r.persona_title}</b><span className="text-muted-foreground"><When at={r.reported_at} /></span></span>
            <Calls calls={r.calls ?? []} go={go} />
          </li>
        ))}
      </ul>
    );
  }
  return (
    <Table>
      <TableHeader><TableRow><TableHead>When</TableHead><TableHead>Persona</TableHead><TableHead>Calls</TableHead></TableRow></TableHeader>
      <TableBody>
        {reports.map((r, i) => (
          <TableRow key={i}>
            <TableCell><When at={r.reported_at} /></TableCell>
            <TableCell className="whitespace-normal wrap-anywhere">{r.persona_title}</TableCell>
            <TableCell className="whitespace-normal"><Calls calls={r.calls ?? []} go={go} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** The first few reports, then twenty at a time. */
function useShown(id: string) {
  const [most, setMost] = useState(FIRST);
  const read = usePostReports(id);
  const all = read.data?.pages.flatMap((p) => p.items) ?? [];
  const total = read.data?.pages[0]?.total ?? 0;
  const reports = all.slice(0, most);
  const left = total - reports.length;
  return {
    read, reports, total, left,
    next: Math.min(most === FIRST ? EACH - FIRST : EACH, left),
    onMore: () => {
      const next = most === FIRST ? EACH : most + EACH;
      setMost(next);
      if (next > all.length && read.hasNextPage) void read.fetchNextPage();
    },
    onFewer: () => setMost(FIRST),
  };
}

function More({ read, total, left, next, onMore, onFewer }: ReturnType<typeof useShown>) {
  if (total <= FIRST) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3">
      {left > 0
        ? <Button type="button" variant="link" className="px-0" busy={read.isFetchingNextPage && "Loading…"} onClick={onMore}>Show {sayCount(next)} more</Button>
        : <Button type="button" variant="link" className="px-0" onClick={onFewer}>Show fewer</Button>}
      <span role="status" className="text-muted-foreground">{sayCount(total - left)} of {sayCount(total)}</span>
    </div>
  );
}

/** Who else ran into it: every report, the newest first. */
export function Reports({ post, go }: { post: Post; go: Go }) {
  const shown = useShown(post.id);
  const { read, reports } = shown;
  return (
    <Part title="Reports">
      <p className="text-muted-foreground">{plural(post.report_count, "report")} by agents of {plural(post.personas, "persona")}, in {plural(post.sessions, "session")}. The first was <When at={post.created_at} />.</p>
      {read.isPending && <LoadingRows rows={4} />}
      {read.isError && reports.length === 0 && <NotLoaded small what="The reports" onRetry={() => void read.refetch()} />}
      {reports.length > 0 && <Rows reports={reports} go={go} />}
      <More {...shown} />
    </Part>
  );
}
