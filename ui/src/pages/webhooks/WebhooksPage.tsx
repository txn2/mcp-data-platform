import { useMemo, useState } from "react";
import { Plus, Webhook } from "lucide-react";
import { useWebhookSourcesHealth, useWebhookStatus } from "@/api/admin/hooks";
import type {
  WebhookCustomSpan,
  WebhookReplicaSpool,
  WebhookSourceHealth,
  WebhookSourceRejection,
  WebhookSourceStatus,
  WebhookStatusOverview,
  WebhookStatusRange,
} from "@/api/admin/types";
import { AttributeCells, AttributeHeads, ListedAttributes, useListedColumns } from "@/components/attributes/ListedAttributes";
import { useProjectListing } from "@/components/projects/ProjectListing";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SectionCard } from "@/components/patterns/SectionCard";
import { relativeTime } from "@/components/provenance/parts";
import { formatBytes } from "@/lib/format";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { HealthTable } from "./HealthTable";
import { RejectionsTable } from "./RejectionsTable";
import { VolumeChart } from "./VolumeChart";
import { WebhookHistory } from "./WebhookHistory";
import {
  HEALTH_HINTS,
  HEALTH_LABELS,
  HEALTH_VARIANTS,
  formatMs,
  outcomeLabel,
  splitCounts,
  volumeSeries,
} from "./webhookOverview";
import { sortNames } from "@/lib/sortByName";
import { NO_FILTER, filterSources } from "./sourceFilter";
import { SourceFilters, useSourceFilter } from "./SourceFilters";

// WebhooksPage is the overview of every inbound webhook source (#1870, #1979),
// read in one request: the request volume by outcome, each source's health,
// counts and response time, and the newest rejected requests across all of
// them. Choosing a source narrows the chart and the rejections to it; the
// rejections are then read for that source alone (#2107), so another
// source's volume never hides them. A row opens the source's page, which is
// where its address and settings are. Until the full answer arrives, the
// sources table is drawn from each source's health alone (view=sources,
// #3098), which reads no series and answers first.

const RANGES: { value: WebhookStatusRange; label: string }[] = [
  { value: "hour", label: "Last hour" },
  { value: "day", label: "Last 24 hours" },
  { value: "week", label: "Last 7 days" },
  { value: "custom", label: "Custom" },
];

/** localInput is a time as a datetime-local input holds it. */
function localInput(ms: number): string {
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** useRange is the range picked and, for a custom one, the span applied. A
 * custom span starts as the last day and is read once both ends are set. */
function useRange() {
  const [range, setRange] = useState<WebhookStatusRange>("hour");
  const [draft, setDraft] = useState(() => ({
    from: localInput(Date.now() - 24 * 3600_000),
    to: localInput(Date.now()),
  }));
  const [applied, setApplied] = useState<WebhookCustomSpan | undefined>(undefined);
  const apply = () => {
    const from = new Date(draft.from);
    const to = new Date(draft.to);
    if (Number.isNaN(from.getTime()) || Number.isNaN(to.getTime()) || to <= from) return;
    setApplied({ from: from.toISOString(), to: to.toISOString() });
  };
  return { range, setRange, draft, setDraft, custom: range === "custom" ? applied : undefined, apply };
}

// ALL is the source picker's value for every source; a Radix select item
// cannot carry an empty value.
const ALL = "__all__";

/** useChosenSource is the source picked in the chart, or "" for every source
 * (one deleted while picked falls back to every source), and the rejections
 * to list: every source's from the overview, or the picked source's read for
 * it alone. */
function useChosenSource(
  range: WebhookStatusRange,
  data: WebhookStatusOverview | undefined,
  custom: WebhookCustomSpan | undefined,
) {
  const [source, setSource] = useState(ALL);
  const names = data?.sources.map((s) => s.name) ?? [];
  const chosen = source !== ALL && names.includes(source) ? source : "";
  const one = useWebhookStatus(range, chosen, chosen !== "", custom);
  return {
    chosen,
    setSource,
    rejections: chosen ? one.data?.rejections : data?.rejections,
    loading: chosen !== "" && one.isLoading,
  };
}

export function WebhooksPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const r = useRange();
  const { data, isLoading, isError } = useWebhookStatus(r.range, "", true, r.custom);
  const health = useWebhookSourcesHealth(isLoading && !data);
  return (
    <div className="space-y-4">
      <div className="flex justify-end">
        <Button type="button" size="sm" onClick={() => onNavigate("/admin/webhooks/new")}>
          <Plus />
          New source
        </Button>
      </div>
      {isError ? (
        <Alert variant="destructive" className="py-2">
          <AlertDescription>
            The webhook sources could not be read. Sources keep receiving whether or not this page can list them.
          </AlertDescription>
        </Alert>
      ) : !isLoading && data?.sources.length === 0 ? (
        <NoSources />
      ) : (
        <Overview data={data} health={health.data?.sources} isLoading={isLoading} r={r} onNavigate={onNavigate} />
      )}
    </div>
  );
}

/** sourceNames is every source there is to show, from the health answer until the full one arrives. */
const sourceNames = (data: WebhookStatusOverview | undefined, health: WebhookSourceHealth[] | undefined) => (data?.sources ?? health ?? []).map((s) => s.name);

/** Overview is the page's sections once there are sources to show. */
function Overview({
  data,
  health,
  isLoading,
  r,
  onNavigate,
}: {
  data: WebhookStatusOverview | undefined;
  /** Each source's health alone, drawn while the full answer loads. */
  health?: WebhookSourceHealth[];
  isLoading: boolean;
  r: ReturnType<typeof useRange>;
  onNavigate: (path: string) => void;
}) {
  const { range } = r;
  const { chosen, setSource, rejections, loading } = useChosenSource(range, data, r.custom);
  const open = (name: string) => onNavigate(`/admin/webhooks/${encodeURIComponent(name)}`);
  const waiting = range === "custom" && !r.custom;
  return (
    <ListedAttributes kind="webhook_source" ids={sourceNames(data, health)} onNavigate={onNavigate}>
      <VolumeSection
        data={data}
        isLoading={isLoading}
        range={range}
        onRange={r.setRange}
        chosen={chosen}
        onSource={setSource}
      />
      {range === "custom" && <CustomRange draft={r.draft} onDraft={r.setDraft} onApply={r.apply} />}
      {isLoading && !data && health ? (
        <HealthTable sources={health} onOpen={open} />
      ) : (
        <SourcesSection sources={data?.sources} isLoading={isLoading} onOpen={open} />
      )}
      <SpoolSection spools={data?.spools} />
      <WebhookHistory data={data} source={chosen} isLoading={isLoading || waiting} />
      <RejectionsSection
        rejections={rejections}
        isLoading={isLoading || loading}
        range={range}
        source={chosen}
        onOpen={open}
      />
    </ListedAttributes>
  );
}

function CustomRange({
  draft,
  onDraft,
  onApply,
}: {
  draft: { from: string; to: string };
  onDraft: (d: { from: string; to: string }) => void;
  onApply: () => void;
}) {
  return (
    <div className="flex flex-wrap items-end gap-2" data-testid="custom-range">
      <label className="flex flex-col gap-1 text-xs text-muted-foreground">
        From
        <Input
          type="datetime-local"
          className="h-8 w-52"
          value={draft.from}
          onChange={(e) => onDraft({ ...draft, from: e.target.value })}
        />
      </label>
      <label className="flex flex-col gap-1 text-xs text-muted-foreground">
        To
        <Input
          type="datetime-local"
          className="h-8 w-52"
          value={draft.to}
          onChange={(e) => onDraft({ ...draft, to: e.target.value })}
        />
      </label>
      <Button type="button" size="sm" onClick={onApply}>
        Show
      </Button>
      <p className="text-xs text-muted-foreground">
        Up to 31 days within the history kept: per minute for 48 hours, per hour after.
      </p>
    </div>
  );
}

function VolumeSection({
  data,
  isLoading,
  range,
  onRange,
  chosen,
  onSource,
}: {
  data: WebhookStatusOverview | undefined;
  isLoading: boolean;
  range: WebhookStatusRange;
  onRange: (r: WebhookStatusRange) => void;
  chosen: string;
  onSource: (s: string) => void;
}) {
  const names = sortNames(data?.sources.map((s) => s.name) ?? []);
  const series = useMemo(
    () => (data ? volumeSeries(data, chosen) : { buckets: [], outcomes: [], total: 0 }),
    [data, chosen],
  );
  return (
    <SectionCard
      title="Requests"
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Select value={chosen === "" ? ALL : chosen} onValueChange={onSource}>
            <SelectTrigger size="sm" className="h-7 w-44 text-xs" aria-label="Source">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All sources</SelectItem>
              {names.map((n) => (
                <SelectItem key={n} value={n}>
                  {n}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="flex flex-wrap gap-1">
            {RANGES.map((r) => (
              <Button
                key={r.value}
                type="button"
                size="xs"
                variant={range === r.value ? "default" : "outline"}
                aria-pressed={range === r.value}
                onClick={() => onRange(r.value)}
              >
                {r.label}
              </Button>
            ))}
          </div>
        </div>
      }
    >
      <VolumeChart
        buckets={series.buckets}
        outcomes={series.outcomes}
        total={series.total}
        isLoading={isLoading}
        bucketSeconds={data?.bucket_seconds}
      />
      {series.total > 0 && (
        <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground" aria-label="Totals by outcome">
          {series.outcomes.map((o) => (
            <li key={o}>
              {outcomeLabel(o)}{" "}
              <span className="font-medium tabular-nums text-foreground">
                {series.buckets.reduce((n, b) => n + (b[o] as number), 0).toLocaleString()}
              </span>
            </li>
          ))}
        </ul>
      )}
    </SectionCard>
  );
}

/** SourcesSection is the sources table under its search box and filters. */
function SourcesSection({
  sources,
  isLoading,
  onOpen,
}: {
  sources: WebhookSourceStatus[] | undefined;
  isLoading: boolean;
  onOpen: (name: string) => void;
}) {
  const [filter, setFilter] = useSourceFilter();
  const all = sources ?? [];
  const projects = useProjectListing("webhook_source", all.map((s) => s.name));
  const shown = filterSources(all, filter).filter((s) => projects.shows(s.name));
  const clear = () => {
    setFilter(NO_FILTER);
    projects.setParam({ project: "", sub: true });
    projects.setTerms([]);
  };
  return (
    <div className="space-y-2">
      <SourceFilters filter={filter} onChange={setFilter} all={all} shown={shown.length} isLoading={isLoading} projects={projects} />
      <SourcesTable
        sources={shown}
        isLoading={isLoading}
        onOpen={onOpen}
        noMatch={!isLoading && all.length > 0 && shown.length === 0}
        onClear={clear}
      />
    </div>
  );
}

function SourcesTable({
  sources,
  isLoading,
  onOpen,
  noMatch,
  onClear,
}: {
  sources: WebhookSourceStatus[] | undefined;
  isLoading: boolean;
  onOpen: (name: string) => void;
  noMatch: boolean;
  onClear: () => void;
}) {
  const span = 9 + useListedColumns().length;
  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Source</TableHead>
            <AttributeHeads className="text-foreground" />
            <TableHead>Health</TableHead>
            <TableHead>Last event</TableHead>
            <TableHead className="text-right">Last hour</TableHead>
            <TableHead className="text-right">Last day</TableHead>
            <TableHead className="text-right">Response time</TableHead>
            <TableHead className="text-right">Pending</TableHead>
            <TableHead className="text-right">Raw files (current window)</TableHead>
            <TableHead>Failing</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {isLoading ? (
            <TableRow>
              <TableCell colSpan={span} className="py-6 text-center text-sm text-muted-foreground">
                Loading...
              </TableCell>
            </TableRow>
          ) : noMatch ? (
            <TableRow>
              <TableCell colSpan={span} className="py-6 text-center text-sm text-muted-foreground">
                No sources match.{" "}
                <button type="button" className="text-primary hover:underline" onClick={onClear}>
                  Clear the search and filters
                </button>
              </TableCell>
            </TableRow>
          ) : (
            (sources ?? []).map((s) => (
              <TableRow key={s.name} className="cursor-pointer" onClick={() => onOpen(s.name)}>
                <TableCell>
                  <div className="font-medium">{s.name}</div>
                  <div className="font-mono text-xs text-muted-foreground">{s.table}</div>
                </TableCell>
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
                <CountsCell counts={s.last_hour} />
                <CountsCell counts={s.last_day} />
                <ResponseTimeCell source={s} />
                <TableCell className="text-right tabular-nums">{s.pending}</TableCell>
                <TableCell
                  className="text-right tabular-nums"
                  title={`95th percentile over the last day: ${s.segments_per_window_p95 ?? 0}`}
                >
                  {s.segments_open_window ?? 0}
                </TableCell>
                <TableCell className="max-w-72">
                  {s.failing > 0 ? (
                    <>
                      <span className="font-medium tabular-nums text-red-700 dark:text-red-300">{s.failing}</span>
                      {s.last_error && (
                        <div className="truncate font-mono text-xs text-muted-foreground" title={s.last_error}>
                          {s.last_error}
                        </div>
                      )}
                    </>
                  ) : (
                    <span className="tabular-nums">0</span>
                  )}
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  );
}

/** CountsCell is a period's accepted requests, and its rejected ones beneath
 * when there were any. */
function CountsCell({ counts }: { counts: Record<string, number> }) {
  const { accepted, rejected } = splitCounts(counts);
  return (
    <TableCell className="text-right tabular-nums">
      <div>{accepted.toLocaleString()} accepted</div>
      {rejected > 0 && <div className="text-xs text-red-700 dark:text-red-300">{rejected.toLocaleString()} rejected</div>}
    </TableCell>
  );
}

/** ResponseTimeCell is how long the last hour's accepted requests waited for
 * their answer: the 99th percentile, and the slowest beneath it. A source with
 * none in the hour falls back to the last day. */
function ResponseTimeCell({ source }: { source: WebhookSourceStatus }) {
  const hour = source.ack_last_hour;
  const span = hour && hour.count > 0 ? hour : source.ack_last_day;
  if (!span || span.count === 0) {
    return <TableCell className="text-right text-muted-foreground">-</TableCell>;
  }
  return (
    <TableCell className="text-right tabular-nums" title="99th percentile, and the slowest request beneath it">
      <div>p99 {formatMs(span.p99_ms)}</div>
      <div className="text-xs text-muted-foreground">
        max {formatMs(span.max_ms)}
        {span === hour ? "" : " (24 hours)"}
      </div>
    </TableCell>
  );
}

const RANGE_PHRASES: Record<WebhookStatusRange, string> = {
  hour: "in the last hour",
  day: "in the last 24 hours",
  week: "in the last 7 days",
  custom: "in the range shown",
};

function RejectionsSection({
  rejections,
  isLoading,
  range,
  source,
  onOpen,
}: {
  rejections: WebhookSourceRejection[] | undefined;
  isLoading: boolean;
  range: WebhookStatusRange;
  source: string;
  onOpen: (name: string) => void;
}) {
  if (isLoading) return null;
  const when = RANGE_PHRASES[range];
  return (
    <SectionCard title="Recent rejections">
      {!rejections || rejections.length === 0 ? (
        <p className="text-xs text-muted-foreground">No request has been rejected {when}.</p>
      ) : (
        <>
          <p className="mb-2 text-xs text-muted-foreground">
            The newest 50 of each outcome {source ? `for ${source}` : "across every source"} {when}. A row counts
            the requests rejected for the same reason within a minute of each other. A request body is never kept.
          </p>
          <RejectionsTable rows={rejections} showSource onOpen={(r) => onOpen(r.source)} />
        </>
      )}
    </SectionCard>
  );
}

/** SpoolSection is every receiver's local spool (#2121): what each replica
 * acknowledged and has not yet drained to object storage. It is shown only
 * where a receiver spools. */
function SpoolSection({ spools }: { spools: WebhookReplicaSpool[] | undefined }) {
  if (!spools || spools.length === 0) return null;
  return (
    <SectionCard title="Spool">
      <p className="mb-2 text-xs text-muted-foreground">
        Each receiver with a spool answers a request once its events are on its own disk, and drains them to
        object storage after. Events waiting here are acknowledged and not yet in a table. A receiver that is not
        reporting has stopped, and drains what it holds when it starts again.
      </p>
      <div className="rounded-md border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Replica</TableHead>
              <TableHead className="text-right">Waiting</TableHead>
              <TableHead className="text-right">Size</TableHead>
              <TableHead>Oldest waiting</TableHead>
              <TableHead className="text-right">Drained</TableHead>
              <TableHead className="text-right">Drain failures</TableHead>
              <TableHead>Last error</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {spools.map((s) => (
              <TableRow key={s.replica}>
                <TableCell>
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-xs" title={s.dir}>
                      {s.replica}
                    </span>
                    <Badge
                      variant={s.reporting ? "success" : "warning"}
                      title={s.reporting ? `Last reported ${relativeTime(s.updated_at)}` : `No report since ${new Date(s.updated_at).toLocaleString()}`}
                    >
                      {s.reporting ? "Reporting" : "Not reporting"}
                    </Badge>
                  </div>
                </TableCell>
                <TableCell className="text-right tabular-nums">{s.events.toLocaleString()}</TableCell>
                <TableCell className="text-right tabular-nums" title={`Bound: ${formatBytes(s.max_bytes)}`}>
                  {formatBytes(s.bytes)}
                </TableCell>
                <TableCell className="text-xs">
                  {s.oldest_at ? (
                    <span title={`${new Date(s.oldest_at).toLocaleString()}; bound: ${formatMs(s.max_age_seconds * 1000)}`}>
                      {relativeTime(s.oldest_at)}
                    </span>
                  ) : (
                    <span className="text-muted-foreground">None</span>
                  )}
                </TableCell>
                <TableCell className="text-right tabular-nums">{s.drained_events.toLocaleString()}</TableCell>
                <TableCell className="text-right tabular-nums">{s.drain_failures.toLocaleString()}</TableCell>
                <TableCell className="max-w-xs truncate text-xs text-muted-foreground" title={s.last_error}>
                  {s.last_error || "None"}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </SectionCard>
  );
}

function NoSources() {
  return (
    <EmptyState icon={Webhook} className="py-10">
      <p className="font-medium text-foreground">No webhook source yet.</p>
      <p className="mx-auto mt-1.5 max-w-lg">
        A source is an address an external system posts events to, such as an email service reporting
        deliveries or a CRM reporting changed contacts. Each event is stored as it arrives, can be queried as a
        table straight away, and is compacted into one Parquet file per window, an hour unless the source sets a shorter one.
      </p>
    </EmptyState>
  );
}
