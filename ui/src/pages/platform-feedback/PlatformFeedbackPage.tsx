import { useMemo, useState } from "react";
import { MessageSquareWarning } from "lucide-react";
import {
  PLATFORM_FEEDBACK_STATUSES,
  usePlatformFeedbackList,
  usePlatformFeedbackSettings,
  type PlatformFeedbackItem,
  type PlatformFeedbackKind,
  type PlatformFeedbackStats,
} from "@/api/admin/hooks";
import { StatCard } from "@/components/cards/StatCard";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SearchInput } from "@/components/patterns/SearchInput";
import { relativeTime } from "@/components/provenance/parts";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { sortNames } from "@/lib/sortByName";
import { PlatformFeedbackPrompts } from "./PlatformFeedbackPrompts";
import { STATUS_LABELS, benefitLabel, closedLabel, statusVariant } from "./platformFeedbackFormat";

const PAGE = 50;

type Tab = PlatformFeedbackKind | "prompts";

interface Filter {
  q: string;
  status: string;
  tool: string;
  /** Improvements by demand (reports, personas, sessions, benefit), else newest reported. */
  rank: boolean;
}

const EMPTY_FILTER: Filter = { q: "", status: "", tool: "", rank: true };

// PlatformFeedbackPage lists what agents reported the platform could not do
// (#2820) and what they propose would make them faster or more capable
// (#2885), each a tab, and how often agents were prompted to post. A repeat of
// an open post is counted on it, so each row is one item with how many times
// it was reported.
export function PlatformFeedbackPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [tab, setTab] = useState<Tab>("blocked");
  const [filter, setFilter] = useState<Filter>(EMPTY_FILTER);
  const [page, setPage] = useState(0);
  // The prompts tab lists no posts but shows the same figures above it.
  const kind: PlatformFeedbackKind = tab === "prompts" ? "blocked" : tab;
  const { data, isLoading, isError } = usePlatformFeedbackList({
    kind,
    rank: kind === "improvement" && filter.rank,
    q: filter.q,
    status: filter.status,
    tool: filter.tool,
    limit: PAGE,
    offset: page * PAGE,
  });
  const enabled = usePlatformFeedbackSettings().data?.enabled;
  const posts = useMemo(() => data?.posts ?? [], [data]);
  const change = (patch: Partial<Filter>) => {
    setFilter((f) => ({ ...f, ...patch }));
    setPage(0);
  };
  const switchTab = (next: string) => {
    setTab(next as Tab);
    setFilter(EMPTY_FILTER);
    setPage(0);
  };
  const settings = () => onNavigate("/admin/settings/platform-feedback");

  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          What agents could not do here, and what they propose would make them faster or more capable.
        </p>
        <Button variant="link" size="sm" className="h-auto p-0" onClick={settings}>
          Settings
        </Button>
      </div>
      <Stats stats={data?.stats} onPrompts={() => switchTab("prompts")} />
      <KindTabs tab={tab} stats={data?.stats} onTab={switchTab} />
      {tab === "prompts" ? (
        <PlatformFeedbackPrompts enabled={enabled} onSettings={settings} />
      ) : (
        <>
          <Filters kind={kind} filter={filter} posts={posts} onChange={change} />
          <PostsBody
            kind={kind}
            filter={filter}
            posts={posts}
            total={data?.total}
            page={page}
            onPage={setPage}
            isLoading={isLoading}
            isError={isError}
            enabled={enabled}
            onOpen={(id) => onNavigate(`/admin/platform-feedback/${encodeURIComponent(id)}`)}
          />
        </>
      )}
    </div>
  );
}

// PostsBody is one kind's posts: loading, failed, empty, or the list.
function PostsBody(p: {
  kind: PlatformFeedbackKind;
  filter: Filter;
  posts: PlatformFeedbackItem[];
  total?: number;
  page: number;
  onPage: (page: number) => void;
  isLoading: boolean;
  isError: boolean;
  enabled: boolean | undefined;
  onOpen: (id: string) => void;
}) {
  if (p.isError) {
    return (
      <Alert variant="destructive">
        <AlertDescription>Platform feedback could not be listed.</AlertDescription>
      </Alert>
    );
  }
  if (p.isLoading) return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (p.posts.length === 0) {
    const filtered = p.filter.q !== "" || p.filter.status !== "" || p.filter.tool !== "";
    return <EmptyState icon={MessageSquareWarning}>{emptyMessage(p.kind, filtered, p.enabled)}</EmptyState>;
  }
  const improvements = p.kind === "improvement";
  return (
    <>
      {improvements ? <ImprovementsList posts={p.posts} onOpen={p.onOpen} /> : <BlockedTable posts={p.posts} onOpen={p.onOpen} />}
      {improvements && p.filter.rank && (
        <p className="text-xs text-muted-foreground">
          Ranked by reports, then personas, then sessions, then benefit: possible first, then fewer steps, fewer calls, fewer
          tokens. A near-duplicate post is counted on its item rather than listed again.
        </p>
      )}
      <Pager shown={p.posts.length} total={p.total ?? p.posts.length} page={p.page} onPage={p.onPage} />
    </>
  );
}

function KindTabs({ tab, stats, onTab }: { tab: Tab; stats?: PlatformFeedbackStats; onTab: (tab: string) => void }) {
  return (
    <Tabs value={tab} onValueChange={onTab}>
      <TabsList aria-label="Kind">
        <TabsTrigger value="blocked">Blocked{count(stats?.open)}</TabsTrigger>
        <TabsTrigger value="improvement">Improvements{count(stats?.improvements_open)}</TabsTrigger>
        <TabsTrigger value="prompts">Prompts and posts</TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

function count(n: number | undefined): string {
  return n === undefined ? "" : ` ${n.toLocaleString()}`;
}

function emptyMessage(kind: PlatformFeedbackKind, filtered: boolean, enabled: boolean | undefined): string {
  if (filtered) return "No post matches.";
  if (enabled === false) return "Platform feedback is off: agents are not told about it and cannot post. Turn it on in Settings.";
  if (kind === "improvement") return "No agent has proposed an improvement yet. Agents are asked to post one after substantial work.";
  return "No agent has reported anything yet.";
}

function Stats({ stats: st, onPrompts }: { stats?: PlatformFeedbackStats; onPrompts: () => void }) {
  const n = (v: number | undefined) => (v === undefined ? "-" : v.toLocaleString());
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
      <StatCard label="Open" value={n(st?.open)} detail="blocked" />
      <StatCard label="Improvements open" value={n(st?.improvements_open)} />
      <StatCard label="Reports this week" value={n(st?.reports_this_week)} />
      <button type="button" className="text-left" onClick={onPrompts} aria-label="Prompts shown this week, see Prompts and posts">
        <StatCard label="Prompts shown this week" value={n(st?.prompts_this_week)} detail="see Prompts and posts" className="h-full hover:border-primary" />
      </button>
      <StatCard label="Refused" value={n(st?.refused_this_week)} detail="held a secret or past a limit, this week" />
      <StatCard label="Delivery failures" value={n(st?.delivery_failures)} />
    </div>
  );
}

function Filters({
  kind,
  filter,
  posts,
  onChange,
}: {
  kind: PlatformFeedbackKind;
  filter: Filter;
  posts: PlatformFeedbackItem[];
  onChange: (patch: Partial<Filter>) => void;
}) {
  // The tools the listed posts name, and the one chosen though no post names it.
  const tools = sortNames(new Set([...posts.map((p) => p.tool).filter(Boolean), ...(filter.tool ? [filter.tool] : [])]));
  const select = "h-9 rounded-md border bg-background px-2 text-sm";
  return (
    <div className="flex flex-wrap gap-2">
      <SearchInput
        aria-label="Search posts"
        placeholder="Search posts"
        value={filter.q}
        onChange={(e) => onChange({ q: e.target.value })}
        className="w-full max-w-xs"
      />
      <select aria-label="Status" className={select} value={filter.status} onChange={(e) => onChange({ status: e.target.value })}>
        <option value="">All statuses</option>
        {PLATFORM_FEEDBACK_STATUSES.map((s) => (
          <option key={s} value={s}>
            {STATUS_LABELS[s]}
          </option>
        ))}
      </select>
      <select aria-label="Tool" className={select} value={filter.tool} onChange={(e) => onChange({ tool: e.target.value })}>
        <option value="">All tools</option>
        {tools.map((t) => (
          <option key={t} value={t}>
            {t}
          </option>
        ))}
      </select>
      {kind === "improvement" && (
        <select
          aria-label="Order"
          className={select}
          value={filter.rank ? "rank" : "recent"}
          onChange={(e) => onChange({ rank: e.target.value === "rank" })}
        >
          <option value="rank">Most reported</option>
          <option value="recent">Last reported</option>
        </select>
      )}
    </div>
  );
}

function StatusBadge({ post }: { post: PlatformFeedbackItem }) {
  return <Badge variant={statusVariant(post.status)}>{closedLabel(post)}</Badge>;
}

function BenefitKind({ kind }: { kind?: string }) {
  const label = benefitLabel(kind);
  return label ? (
    <Badge variant="outline" className="font-normal">
      {label}
    </Badge>
  ) : null;
}

function BlockedTable({ posts, onOpen }: { posts: PlatformFeedbackItem[]; onOpen: (id: string) => void }) {
  return (
    <div className="overflow-x-auto rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Trying to</TableHead>
            <TableHead>Blocked by</TableHead>
            <TableHead>Tool</TableHead>
            <TableHead>Count</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Last reported</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {posts.map((p) => (
            <TableRow key={p.id}>
              <TableCell className="max-w-xs">
                <button type="button" className="text-left text-primary hover:underline" onClick={() => onOpen(p.id)}>
                  {p.trying_to}
                </button>
              </TableCell>
              <TableCell className="max-w-sm text-sm">{p.blocked_by}</TableCell>
              <TableCell className="font-mono text-xs">
                {p.tool || <span className="font-sans text-muted-foreground">None</span>}
              </TableCell>
              <TableCell className="font-semibold tabular-nums">{p.report_count}</TableCell>
              <TableCell>
                <StatusBadge post={p} />
              </TableCell>
              <TableCell className="text-xs text-muted-foreground">{relativeTime(p.last_reported_at)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

// ImprovementsList is the improvements as a table, and as cards at phone width.
function ImprovementsList({ posts, onOpen }: { posts: PlatformFeedbackItem[]; onOpen: (id: string) => void }) {
  return (
    <>
      <div className="hidden overflow-x-auto rounded-md border md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Observed</TableHead>
              <TableHead>Proposal</TableHead>
              <TableHead>Benefit</TableHead>
              <TableHead className="text-right">Reports</TableHead>
              <TableHead className="text-right">Personas</TableHead>
              <TableHead className="text-right">Sessions</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {posts.map((p) => (
              <TableRow key={p.id}>
                <TableCell className="max-w-xs">
                  <button type="button" className="text-left text-primary hover:underline" onClick={() => onOpen(p.id)}>
                    {p.observed}
                  </button>
                </TableCell>
                <TableCell className="max-w-xs text-sm">{p.proposal}</TableCell>
                <TableCell className="max-w-xs text-sm">
                  <div className="flex flex-col items-start gap-1">
                    <BenefitKind kind={p.benefit_kind} />
                    <span>{p.benefit}</span>
                  </div>
                </TableCell>
                <TableCell className="text-right font-semibold tabular-nums">{p.report_count}</TableCell>
                <TableCell className="text-right tabular-nums">{p.personas}</TableCell>
                <TableCell className="text-right tabular-nums">{p.sessions}</TableCell>
                <TableCell>
                  <StatusBadge post={p} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul className="space-y-2 md:hidden" aria-label="Improvements">
        {posts.map((p) => (
          <li key={p.id} className="rounded-md border p-3">
            <button type="button" className="text-left text-sm font-medium text-primary hover:underline" onClick={() => onOpen(p.id)}>
              {p.observed}
            </button>
            <p className="mt-1 text-sm">{p.proposal}</p>
            <p className="mt-1 text-xs text-muted-foreground">
              {p.report_count} report{p.report_count === 1 ? "" : "s"} · {p.personas} persona{p.personas === 1 ? "" : "s"} ·{" "}
              {p.sessions} session{p.sessions === 1 ? "" : "s"} · {closedLabel(p)}
            </p>
          </li>
        ))}
      </ul>
    </>
  );
}

function Pager({ shown, total, page, onPage }: { shown: number; total: number; page: number; onPage: (p: number) => void }) {
  return (
    <div className="flex items-center justify-between">
      <span className="text-xs text-muted-foreground">
        Showing {shown} of {total}
      </span>
      <div className="flex gap-2">
        <Button size="sm" variant="outline" disabled={page === 0} onClick={() => onPage(page - 1)}>
          Previous
        </Button>
        <Button size="sm" variant="outline" disabled={(page + 1) * PAGE >= total} onClick={() => onPage(page + 1)}>
          Next
        </Button>
      </div>
    </div>
  );
}
