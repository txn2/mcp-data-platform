import { useState } from "react";
import { MessageSquareWarning, X } from "lucide-react";
import {
  PLATFORM_FEEDBACK_STATUSES,
  usePlatformFeedbackList,
  usePlatformFeedbackSettings,
  type PlatformFeedbackFacets,
  type PlatformFeedbackKind,
  type PlatformFeedbackList,
  type PlatformFeedbackStats,
} from "@/api/admin/hooks";
import { EmptyState } from "@/components/patterns/EmptyState";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { sortNames } from "@/lib/sortByName";
import { PlatformFeedbackPosts } from "./PlatformFeedbackList";
import { PlatformFeedbackPrompts } from "./PlatformFeedbackPrompts";
import { STATUS_LABELS, plural, statusLabel } from "./platformFeedbackFormat";

const PAGE = 50;

type Tab = PlatformFeedbackKind | "prompts";

interface Filter {
  q: string;
  /** "" is every status. */
  status: string;
  tool: string;
  deliveryFailed: boolean;
  /** Improvements by demand (reports, personas, sessions, benefit), else newest reported. */
  rank: boolean;
}

const START: Filter = { q: "", status: "open", tool: "", deliveryFailed: false, rank: true };

// usePosts reads one page of a kind's posts. What the filters and counts show
// stays on screen while the next page loads.
function usePosts(kind: PlatformFeedbackKind, filter: Filter, page: number) {
  const { data, isError } = usePlatformFeedbackList({
    kind,
    rank: kind === "improvement" && filter.rank,
    q: filter.q,
    status: filter.status,
    tool: filter.tool,
    deliveryFailed: filter.deliveryFailed,
    limit: PAGE,
    offset: (page - 1) * PAGE,
  });
  const [last, setLast] = useState<{ kind: PlatformFeedbackKind; data: PlatformFeedbackList }>();
  if (data && last?.data !== data) setLast({ kind, data });
  return { data, isError, ...counts(kind, data, last) };
}

// counts is what the tabs and filters show: the loaded page's, else the page
// before it, whose status counts and tools hold only for the same kind.
function counts(
  kind: PlatformFeedbackKind,
  data: PlatformFeedbackList | undefined,
  last: { kind: PlatformFeedbackKind; data: PlatformFeedbackList } | undefined,
): { stats?: PlatformFeedbackStats; facets?: PlatformFeedbackFacets } {
  if (data) return data;
  return { stats: last?.data.stats, facets: last?.kind === kind ? last.data.facets : undefined };
}

// failedTab is the tab with posts whose delivery failed: the one open, if it
// has any.
function failedTab(kind: PlatformFeedbackKind, stats: PlatformFeedbackStats): PlatformFeedbackKind {
  if (kind === "improvement") return stats.improvements_failed > 0 ? "improvement" : "blocked";
  return stats.blocked_failed > 0 ? "blocked" : "improvement";
}

// PlatformFeedbackPage lists what agents reported the platform could not do
// (#2820) and what they propose would make them faster or more capable
// (#2885), each a tab that starts on what is open (#2923), and how often agents
// were prompted to post. A repeat of an open post is counted on it, so each row
// is one item with how many times it was reported.
export function PlatformFeedbackPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [tab, setTab] = useState<Tab>("blocked");
  const [filter, setFilter] = useState<Filter>(START);
  const [page, setPage] = useState(1);
  // The prompts tab lists no posts but shows the same counts on the tabs.
  const kind: PlatformFeedbackKind = tab === "prompts" ? "blocked" : tab;
  const { data, isError, stats, facets } = usePosts(kind, filter, page);
  // Changing the status of the last post on a page leaves the page empty.
  if (page > 1 && data?.posts.length === 0) setPage(1);
  const enabled = usePlatformFeedbackSettings().data?.enabled;

  const change = (patch: Partial<Filter>) => {
    setFilter((f) => ({ ...f, ...patch }));
    setPage(1);
  };
  const switchTab = (next: Tab, patch: Partial<Filter> = {}) => {
    setTab(next);
    setFilter({ ...START, ...patch });
    setPage(1);
  };
  const settings = () => onNavigate("/admin/settings/platform-feedback");

  return (
    <div className="@container space-y-4">
      <div className="flex items-start justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          What agents could not do here, and what they propose would make them faster or more capable.
        </p>
        <Button variant="link" size="sm" className="h-auto p-0" onClick={settings}>
          Settings
        </Button>
      </div>
      <KindTabs tab={tab} stats={stats} onTab={(t) => switchTab(t)} />
      {tab === "prompts" ? (
        <PlatformFeedbackPrompts enabled={enabled} onSettings={settings} />
      ) : (
        <>
          {stats && (
            <Summary
              stats={stats}
              onPrompts={() => switchTab("prompts")}
              onFailed={() => switchTab(failedTab(kind, stats), { deliveryFailed: true, status: "" })}
            />
          )}
          <Filters kind={kind} filter={filter} facets={facets} onChange={change} />
          <PostsBody
            kind={kind}
            filter={filter}
            data={data}
            page={page}
            onPage={setPage}
            onChange={change}
            isError={isError}
            enabled={enabled}
            onSettings={settings}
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
  data?: PlatformFeedbackList;
  page: number;
  onPage: (page: number) => void;
  onChange: (patch: Partial<Filter>) => void;
  isError: boolean;
  enabled: boolean | undefined;
  onSettings: () => void;
  onOpen: (id: string) => void;
}) {
  if (p.isError) {
    return (
      <Alert variant="destructive">
        <AlertDescription>Platform feedback could not be listed.</AlertDescription>
      </Alert>
    );
  }
  if (!p.data) return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (p.data.posts.length === 0) {
    return <NoPosts kind={p.kind} filter={p.filter} facets={p.data.facets} enabled={p.enabled} onChange={p.onChange} onSettings={p.onSettings} />;
  }
  return (
    <>
      <PlatformFeedbackPosts posts={p.data.posts} onOpen={p.onOpen} />
      {p.data.total > PAGE ? (
        <Pager page={p.page} perPage={PAGE} total={p.data.total} onPage={p.onPage} />
      ) : (
        <p className="text-xs text-muted-foreground">{plural(p.data.total, "post")}</p>
      )}
    </>
  );
}

interface NoPostsProps {
  kind: PlatformFeedbackKind;
  filter: Filter;
  facets: PlatformFeedbackFacets;
  enabled: boolean | undefined;
  onChange: (patch: Partial<Filter>) => void;
  onSettings: () => void;
}

// NoPosts says why the list is empty and offers what there is instead.
function NoPosts(p: NoPostsProps) {
  if (p.filter.q || p.filter.tool || p.filter.deliveryFailed) return <NoMatch {...p} />;
  if (total(p.facets) > 0) return <NoneInStatus {...p} />;
  if (p.enabled === false) {
    return (
      <EmptyState
        icon={MessageSquareWarning}
        action={
          <Button size="sm" variant="outline" onClick={p.onSettings}>
            Turn it on in Settings
          </Button>
        }
      >
        Platform feedback is off: agents are not told about it and cannot post.
      </EmptyState>
    );
  }
  return (
    <EmptyState icon={MessageSquareWarning}>
      {p.kind === "improvement"
        ? "No agent has proposed an improvement yet. Agents are asked to post one after substantial work."
        : "No agent has reported anything yet."}
    </EmptyState>
  );
}

function NoMatch({ filter, onChange }: NoPostsProps) {
  return (
    <EmptyState
      icon={MessageSquareWarning}
      action={
        <Button size="sm" variant="outline" onClick={() => onChange({ q: "", tool: "", deliveryFailed: false })}>
          Clear filters
        </Button>
      }
    >
      {filter.status ? `No ${statusLabel(filter.status).toLowerCase()} post matches.` : "No post matches."}
    </EmptyState>
  );
}

function NoneInStatus({ filter, facets, onChange }: NoPostsProps) {
  return (
    <EmptyState
      icon={MessageSquareWarning}
      action={
        <div className="flex flex-wrap justify-center gap-2">
          {facets.done > 0 && (
            <Button size="sm" variant="outline" onClick={() => onChange({ status: "done" })}>
              Show {facets.done.toLocaleString()} shipped
            </Button>
          )}
          <Button size="sm" variant="outline" onClick={() => onChange({ status: "" })}>
            Show all {total(facets).toLocaleString()}
          </Button>
        </div>
      }
    >
      Nothing is {statusLabel(filter.status).toLowerCase()}.
    </EmptyState>
  );
}

function total(f: PlatformFeedbackFacets): number {
  return PLATFORM_FEEDBACK_STATUSES.reduce((n, s) => n + f[s], 0);
}

function KindTabs({ tab, stats, onTab }: { tab: Tab; stats?: PlatformFeedbackStats; onTab: (tab: Tab) => void }) {
  return (
    <Tabs value={tab} onValueChange={(t) => onTab(t as Tab)}>
      <TabsList aria-label="Kind">
        <TabsTrigger value="blocked">Blocked{count(stats?.open)}</TabsTrigger>
        <TabsTrigger value="improvement">Improvements{count(stats?.improvements_open)}</TabsTrigger>
        <TabsTrigger value="prompts" aria-label="Prompts and posts">
          <span>
            Prompts<span className="max-sm:hidden"> and posts</span>
          </span>
        </TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

function count(n: number | undefined): string {
  return n === undefined ? "" : ` ${n.toLocaleString()}`;
}

// Summary is the week in one line; what went wrong shows only when it did.
function Summary({ stats, onPrompts, onFailed }: { stats: PlatformFeedbackStats; onPrompts: () => void; onFailed: () => void }) {
  const link = "h-auto p-0 text-sm";
  return (
    <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground">
      <span>{plural(stats.reports_this_week, "report")} this week</span>
      <Button variant="link" className={link} onClick={onPrompts}>
        {plural(stats.prompts_this_week, "prompt")} this week
      </Button>
      {stats.refused_this_week > 0 && <span>{stats.refused_this_week.toLocaleString()} refused this week</span>}
      {stats.delivery_failures > 0 && (
        <Button variant="link" className={`${link} text-destructive`} onClick={onFailed}>
          {stats.delivery_failures === 1 ? "1 delivery" : `${stats.delivery_failures.toLocaleString()} deliveries`} failed
        </Button>
      )}
    </p>
  );
}

function Filters({
  kind,
  filter,
  facets,
  onChange,
}: {
  kind: PlatformFeedbackKind;
  filter: Filter;
  facets?: PlatformFeedbackFacets;
  onChange: (patch: Partial<Filter>) => void;
}) {
  const statuses = [
    ...PLATFORM_FEEDBACK_STATUSES.map((s) => ({ value: s as string, label: `${STATUS_LABELS[s]}${count(facets?.[s])}` })),
    { value: "", label: `All${count(facets && total(facets))}` },
  ];
  // Every tool a post of this kind names, and the one chosen.
  const tools = sortNames(new Set([...(facets?.tools ?? []), ...(filter.tool ? [filter.tool] : [])]));
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div role="group" aria-label="Status" className="hidden flex-wrap gap-1.5 @xl:flex">
          {statuses.map((s) => (
            <Button
              key={s.value}
              size="sm"
              variant={filter.status === s.value ? "default" : "outline"}
              aria-pressed={filter.status === s.value}
              className="rounded-full"
              onClick={() => onChange({ status: s.value })}
            >
              {s.label}
            </Button>
          ))}
        </div>
        <div className="flex w-full flex-wrap gap-2 @3xl:w-auto">
          <SearchInput
            aria-label="Search posts"
            placeholder="Search posts"
            value={filter.q}
            onChange={(e) => onChange({ q: e.target.value })}
            className="w-full @xl:w-56"
          />
          <FilterSelect
            label="Status"
            value={filter.status}
            onChange={(status) => onChange({ status })}
            options={statuses}
            className="flex-1 @xl:hidden"
          />
          <FilterSelect
            label="Tool"
            value={filter.tool}
            onChange={(tool) => onChange({ tool })}
            options={[{ value: "", label: "All tools" }, ...tools.map((t) => ({ value: t, label: t }))]}
            className="flex-1 @xl:flex-none"
          />
          {kind === "improvement" && (
            <FilterSelect
              label="Order"
              value={filter.rank ? "rank" : "recent"}
              onChange={(v) => onChange({ rank: v === "rank" })}
              options={[
                { value: "rank", label: "Most reported" },
                { value: "recent", label: "Last reported" },
              ]}
              className="w-full @xl:w-auto"
            />
          )}
        </div>
      </div>
      {filter.deliveryFailed && (
        <Button
          size="sm"
          variant="outline"
          className="rounded-full text-destructive"
          aria-label="Delivery failed, remove this filter"
          onClick={() => onChange({ deliveryFailed: false })}
        >
          Delivery failed
          <X aria-hidden />
        </Button>
      )}
    </div>
  );
}
