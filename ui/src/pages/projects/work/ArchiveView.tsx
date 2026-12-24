import { useEffect, useState } from "react";
import { Archive, ArchiveRestore, ArrowDownWideNarrow, ArrowUpNarrowWide, CalendarRange, Filter, X } from "lucide-react";
import { useArchive, useArchiveItems, type ArchiveFilter, type ArchiveOutcome, type ArchiveResult, type ArchiveSort, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useDebounced } from "@/lib/useDebounced";
import { errorText, formatDate } from "../projectFormat";
import { StateIcon } from "./StateIcon";
import { Avatar } from "./WorkBoard";
import { itemCount, narrowed, OUTCOME_LABEL, person, STATE_LABEL } from "./workModel";

// ArchiveView is a project's archived work items (#3575): searched, filtered,
// sorted and paged by the server, for everyone who opens the project. A Lead
// selects items here to restore.

const SELECT = "h-8 max-w-full rounded-md border bg-background px-2 text-xs";
const SEARCH_WAIT_MS = 300;

interface Props {
  project: string;
  filter: ArchiveFilter;
  epics: Epic[];
  team: string[];
  /** onFilter shows the archive narrowed, ordered or paged another way. */
  onFilter: (f: ArchiveFilter) => void;
  onOpen: (ref: string) => void;
}

export function ArchiveView({ project, filter, epics, team, onFilter, onOpen }: Props) {
  const { data, error, refetch, page } = useArchivePage(project, filter, onFilter);
  const restore = useArchiveItems(project, "restore");
  return (
    <div className="space-y-3">
      <ArchiveFilters filter={filter} epics={epics} team={team} onFilter={(f) => onFilter({ ...f, offset: undefined })} />
      <RestoreNotice result={restore.data} error={restore.error} />
      {error && !data && (
        <LoadFailed title="The archive could not be loaded" onRetry={() => void refetch()}>
          {errorText(error, "Try again in a moment.")}
        </LoadFailed>
      )}
      {!error && !data && <Loading />}
      {data && (
        <Results
          key={JSON.stringify(filter)}
          items={data.items}
          total={data.total}
          narrowed={narrowed(filter)}
          canRestore={data.can_archive}
          restoring={restore.isPending}
          onRestore={(refs, done) => restore.mutate(refs, { onSuccess: done })}
          onOpen={onOpen}
          onClear={() => onFilter({ sort: filter.sort, order: filter.order })}
        />
      )}
      {page && <Pager {...page} />}
    </div>
  );
}

/**
 * useArchivePage is the page of the archive asked for, and its pager when
 * there is more than one. A page past the end, as when its items were all
 * restored, moves to the last one there is and shows as loading until then.
 */
function useArchivePage(project: string, filter: ArchiveFilter, onFilter: (f: ArchiveFilter) => void) {
  const { data, error, isPlaceholderData, refetch } = useArchive(project, filter);
  const { total, limit } = { total: 0, limit: 50, ...data };
  const offset = filter.offset ?? 0;
  const past = !isPlaceholderData && total > 0 && offset >= total;
  useEffect(() => {
    if (past) onFilter({ ...filter, offset: Math.floor((total - 1) / limit) * limit });
  }, [past, filter, total, limit, onFilter]);
  const page = total > limit ? { page: Math.floor(offset / limit) + 1, perPage: limit, total, onPage: (p: number) => onFilter({ ...filter, offset: (p - 1) * limit }) } : null;
  return { data: past ? undefined : data, error, refetch, page };
}

/** RestoreNotice is what the last restore came to: how many came back, and each left in the archive with why. */
function RestoreNotice({ result, error }: { result?: ArchiveResult; error: Error | null }) {
  return (
    <div role="status" aria-live="polite" className="space-y-2 empty:hidden">
      {result && result.items.length > 0 && <p className="text-sm">{itemCount(result.items.length)} restored.</p>}
      {((result && result.refused.length > 0) || error) && (
        <Alert variant="destructive">
          <AlertDescription>
            {error ? (
              errorText(error, "Nothing was restored.")
            ) : (
              <ul>
                {result?.refused.map((r) => (
                  <li key={r.ref}>{r.reason}</li>
                ))}
              </ul>
            )}
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

const DATES = [
  { from: "closed_from", to: "closed_to", label: "Closed" },
  { from: "archived_from", to: "archived_to", label: "Archived" },
] as const;

function ArchiveFilters({ filter, epics, team, onFilter }: { filter: ArchiveFilter; epics: Epic[]; team: string[]; onFilter: (f: ArchiveFilter) => void }) {
  const dated = DATES.some((d) => filter[d.from] || filter[d.to]);
  const [dates, setDates] = useState(dated);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Search value={filter.q ?? ""} onChange={(q) => onFilter({ ...filter, q })} />
        <select aria-label="Epic" className={`${SELECT} sm:max-w-48`} value={filter.epic ?? ""} onChange={(e) => onFilter({ ...filter, epic: e.target.value })}>
          <option value="">Epic: any</option>
          {epics.map((e) => (
            <option key={e.id} value={e.id}>
              Epic: {e.title}
            </option>
          ))}
        </select>
        <select aria-label="Assignee" className={`${SELECT} sm:max-w-48`} value={filter.assignee ?? ""} onChange={(e) => onFilter({ ...filter, assignee: e.target.value })}>
          <option value="">Assignee: anyone</option>
          <option value="me">Assignee: me</option>
          <option value="none">Assignee: nobody</option>
          {team.map((m) => (
            <option key={m} value={m}>
              Assignee: {m}
            </option>
          ))}
        </select>
        <select aria-label="Outcome" className={SELECT} value={filter.outcome ?? ""} onChange={(e) => onFilter({ ...filter, outcome: (e.target.value || undefined) as ArchiveOutcome | undefined })}>
          <option value="">Outcome: any</option>
          <option value="done">Outcome: done</option>
          <option value="dropped">Outcome: dropped</option>
          <option value="backlog">Not closed, from Backlog</option>
        </select>
        <Button type="button" variant={dated ? "secondary" : "outline"} size="sm" aria-expanded={dates} onClick={() => setDates(!dates)}>
          <CalendarRange aria-hidden="true" />
          Dates
        </Button>
        <Order filter={filter} onFilter={onFilter} />
      </div>
      {dates && (
        <div className="flex flex-wrap gap-x-6 gap-y-2">
          {DATES.map((d) => (
            <fieldset key={d.label} className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <legend className="sr-only">{d.label}</legend>
              <span aria-hidden="true">{d.label}</span>
              <Input aria-label={`${d.label} from`} type="date" className="h-8 w-36 text-xs" value={filter[d.from] ?? ""} onChange={(e) => onFilter({ ...filter, [d.from]: e.target.value })} />
              to
              <Input aria-label={`${d.label} to`} type="date" className="h-8 w-36 text-xs" value={filter[d.to] ?? ""} onChange={(e) => onFilter({ ...filter, [d.to]: e.target.value })} />
            </fieldset>
          ))}
        </div>
      )}
    </div>
  );
}

/** Search sends what is typed once the reader pauses. */
function Search({ value, onChange }: { value: string; onChange: (q: string) => void }) {
  const [typed, setTyped] = useState(value);
  // sent is the search the archive was last asked for from here, so one
  // cleared elsewhere empties the box.
  const [sent, setSent] = useState(value);
  const settled = useDebounced(typed, SEARCH_WAIT_MS);
  if (value !== sent) {
    setSent(value);
    if (value !== typed.trim()) setTyped(value);
  }
  useEffect(() => {
    if (settled === typed && settled.trim() !== sent) onChange(settled.trim());
  }, [settled, typed, sent, onChange]);
  return <SearchInput className="w-full sm:w-64" inputClassName="h-8" aria-label="Search the archive" placeholder="Search archived work" value={typed} onChange={(e) => setTyped(e.target.value)} />;
}

function Order({ filter, onFilter }: { filter: ArchiveFilter; onFilter: (f: ArchiveFilter) => void }) {
  const up = filter.order === "asc";
  const Icon = up ? ArrowUpNarrowWide : ArrowDownWideNarrow;
  return (
    <span className="flex items-center gap-1 sm:ml-auto">
      <select aria-label="Sort by" className={SELECT} value={filter.sort ?? "archived"} onChange={(e) => onFilter({ ...filter, sort: e.target.value as ArchiveSort })}>
        <option value="archived">Sort: date archived</option>
        <option value="closed">Sort: date closed</option>
        <option value="reference">Sort: reference</option>
        <option value="title">Sort: title</option>
      </select>
      <Button type="button" variant="outline" size="icon-sm" title={up ? "Ascending" : "Descending"} aria-label={up ? "Sorted ascending, sort descending" : "Sorted descending, sort ascending"} onClick={() => onFilter({ ...filter, order: up ? undefined : "asc" })}>
        <Icon />
      </Button>
    </span>
  );
}

function Results({
  items,
  total,
  narrowed: some,
  canRestore,
  restoring,
  onRestore,
  onOpen,
  onClear,
}: {
  items: WorkItem[];
  total: number;
  narrowed: boolean;
  canRestore: boolean;
  restoring: boolean;
  onRestore: (refs: string[], done: () => void) => void;
  onOpen: (ref: string) => void;
  onClear: () => void;
}) {
  const [picked, setPicked] = useState<string[]>([]);
  if (items.length === 0) return <Nothing narrowed={some} onClear={onClear} />;
  // An item restored since it was picked is no longer here to restore.
  const chosen = items.map((it) => it.reference).filter((r) => picked.includes(r));
  const all = chosen.length === items.length;
  return (
    <div className="rounded-md border">
      <div className="flex min-h-11 flex-wrap items-center gap-2 border-b bg-muted/40 px-3 py-1.5 text-xs text-muted-foreground">
        {canRestore && (
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              className="size-4"
              checked={all}
              ref={(el) => {
                if (el) el.indeterminate = chosen.length > 0 && !all;
              }}
              onChange={() => setPicked(all ? [] : items.map((it) => it.reference))}
            />
            Select all on this page
          </label>
        )}
        <span>{chosen.length > 0 ? `${chosen.length} selected` : `${itemCount(total)} ${some ? "match" : "archived"}`}</span>
        {canRestore && (
          <Button type="button" size="sm" className="ml-auto" disabled={chosen.length === 0 || restoring} onClick={() => onRestore(chosen, () => setPicked([]))}>
            <ArchiveRestore aria-hidden="true" />
            {restoring ? "Restoring…" : "Restore"}
          </Button>
        )}
      </div>
      <ul aria-label="Archived work items" className="divide-y">
        {items.map((it) => (
          <ArchivedRow
            key={it.id}
            item={it}
            picked={picked.includes(it.reference)}
            onPick={canRestore ? () => setPicked((p) => (p.includes(it.reference) ? p.filter((r) => r !== it.reference) : [...p, it.reference])) : undefined}
            onOpen={() => onOpen(it.reference)}
          />
        ))}
      </ul>
    </div>
  );
}

function ArchivedRow({ item, picked, onPick, onOpen }: { item: WorkItem; picked: boolean; onPick?: () => void; onOpen: () => void }) {
  return (
    <li className="flex items-start gap-3 px-3 py-2.5 text-sm">
      {onPick && <input type="checkbox" className="mt-0.5 size-4 flex-none" aria-label={`Select ${item.reference}`} checked={picked} onChange={onPick} />}
      <div className="min-w-0 flex-1 space-y-0.5">
        <div className="flex min-w-0 items-baseline gap-2">
          <span className="flex-none font-mono text-xs text-muted-foreground">{item.reference}</span>
          <button type="button" className="min-w-0 break-words text-left hover:underline" onClick={onOpen}>
            {item.title}
          </button>
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <StateIcon state={item.state} className="size-3" />
            {endedText(item)}
          </span>
          <span>{item.epic_title}</span>
          <span>
            Archived {formatDate(item.archived_at ?? "")} by {person(item.archived_by)}
          </span>
        </div>
      </div>
      <Avatar email={item.assignee} />
    </li>
  );
}

/** endedText is how an archived item ended and when it closed, or the column it was archived from. */
function endedText(item: WorkItem): string {
  if (item.state !== "closed") return STATE_LABEL[item.state];
  return `${OUTCOME_LABEL[item.outcome ?? ""] ?? STATE_LABEL.closed} ${formatDate(item.state_at)}`;
}

function Nothing({ narrowed: some, onClear }: { narrowed: boolean; onClear: () => void }) {
  const Icon = some ? Filter : Archive;
  return (
    <div className="flex flex-col items-center gap-2.5 rounded-md border px-6 py-14 text-center">
      <Icon className="size-7 text-muted-foreground" aria-hidden="true" />
      <h2 className="text-base font-semibold">{some ? "No archived work items match" : "No archived work items"}</h2>
      {some ? (
        <Button type="button" variant="outline" size="sm" onClick={onClear}>
          <X aria-hidden="true" />
          Clear filters
        </Button>
      ) : (
        <p className="max-w-prose text-sm text-muted-foreground">A Lead archives work items that are Closed or in Backlog, from the board. They show here.</p>
      )}
    </div>
  );
}

function Loading() {
  return (
    <ul aria-label="Loading archived work items" aria-busy="true" className="divide-y rounded-md border">
      {[0, 1, 2, 3].map((n) => (
        <li key={n} className="flex items-center gap-3 px-3 py-3">
          <span className="h-3 w-12 animate-pulse rounded bg-muted" />
          <span className="h-3 flex-1 animate-pulse rounded bg-muted" />
        </li>
      ))}
    </ul>
  );
}
