import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import type { Asset } from "@/api/portal/types";
import type { FacetCount, ViewRun } from "@/api/portal/hooks/views";
import { Badge } from "@/components/ui/badge";
import { useIsMobile } from "@/hooks/useIsMobile";
import { shortDate, STATUS_LABELS } from "./viewText";

// ViewBoard lays a view's assets out in columns (#2505): by status, always the
// four columns so an empty one reads as zero, or by tag, the tags with the
// most assets (only the view's own tags when it filters on tags), an asset
// with two tags in both. A column's count is the server's count of what this
// person can open. Cards are links: status is changed on the asset, never by
// dragging. On a phone each column is a section that opens and closes.

export const MAX_TAG_COLUMNS = 12;
const CARDS_SHOWN = 3;

export interface BoardColumn {
  key: string;
  label: string;
  /** The server's count; undefined where the server does not count it. */
  count?: number;
  assets: Asset[];
}

const STATUS_ORDER = ["draft", "published", "deprecated", "none"] as const;

function countOf(groups: FacetCount[], value: string): number {
  return groups.find((g) => g.value === value)?.count ?? 0;
}

/** The columns a board by status shows: always all four. */
export function statusColumns(run: ViewRun): BoardColumn[] {
  return STATUS_ORDER.map((s) => ({
    key: s,
    label: STATUS_LABELS[s]!,
    count: countOf(run.groups.statuses, s),
    assets: run.data.filter((a) => (a.status?.value ?? "none") === s),
  }));
}

/**
 * The columns a board by tag shows: the view's own tags when it filters on
 * tags, else the tags with the most assets; then the assets with none of
 * those. The server counts no untagged assets, so that column carries a count
 * only when every asset of the view is loaded.
 */
export function tagColumns(run: ViewRun): BoardColumn[] {
  const own = run.view.filters.tags ?? [];
  const tags = own.length > 0 ? own : run.groups.tags.slice(0, MAX_TAG_COLUMNS).map((t) => t.value);
  const cols: BoardColumn[] = tags.map((t) => ({
    key: `tag:${t}`,
    label: t,
    count: countOf(run.groups.tags, t),
    assets: run.data.filter((a) => (a.tags ?? []).includes(t)),
  }));
  const rest = run.data.filter((a) => !(a.tags ?? []).some((t) => tags.includes(t)));
  const allLoaded = run.data.length >= run.total;
  if (own.length === 0 && (rest.length > 0 || !allLoaded)) {
    const anyTagged = rest.some((a) => (a.tags ?? []).length > 0);
    cols.push({
      key: "rest",
      label: anyTagged ? "Other tags" : "No tag",
      count: allLoaded ? rest.length : undefined,
      assets: rest,
    });
  }
  return cols;
}

export function ViewBoard({ run, by, onNavigate }: { run: ViewRun; by: "status" | "tag"; onNavigate: (path: string) => void }) {
  const phone = useIsMobile();
  const columns = by === "status" ? statusColumns(run) : tagColumns(run);
  const shownTags = by === "tag" ? columns.map((c) => c.label) : [];
  if (phone) {
    return (
      <div className="space-y-2" data-testid="view-board">
        {columns.map((c, i) => (
          <PhoneSection key={c.key} column={c} startOpen={i === 0} onNavigate={onNavigate} shownTags={shownTags} />
        ))}
      </div>
    );
  }
  return (
    <div className="overflow-x-auto pb-2" data-testid="view-board">
      <div className="flex gap-3">
        {columns.map((c) => (
          <section key={c.key} aria-label={c.label} className="w-64 flex-none rounded-lg border bg-muted/30 p-2">
            <ColumnHead column={c} />
            <Cards column={c} onNavigate={onNavigate} shownTags={shownTags} />
          </section>
        ))}
      </div>
    </div>
  );
}

function ColumnHead({ column }: { column: BoardColumn }) {
  return (
    <h3 className="mb-2 flex items-center justify-between px-1 text-sm font-semibold">
      <span className="truncate">{column.label}</span>
      {column.count !== undefined && <span className="text-muted-foreground" data-testid="column-count">{column.count}</span>}
    </h3>
  );
}

function Cards({ column, onNavigate, shownTags }: { column: BoardColumn; onNavigate: (path: string) => void; shownTags: string[] }) {
  const [expanded, setExpanded] = useState(false);
  if (column.assets.length === 0) {
    return <p className="px-1 py-3 text-xs text-muted-foreground">None you can open</p>;
  }
  const shown = expanded ? column.assets : column.assets.slice(0, CARDS_SHOWN);
  const more = column.assets.length - shown.length;
  return (
    <ul className="space-y-2">
      {shown.map((a) => (
        <li key={a.id}>
          <Card asset={a} column={column} onNavigate={onNavigate} shownTags={shownTags} />
        </li>
      ))}
      {more > 0 && (
        <li>
          <button type="button" className="w-full rounded-md px-2 py-1 text-left text-xs text-primary hover:underline" onClick={() => setExpanded(true)}>
            Show {more} more
          </button>
        </li>
      )}
    </ul>
  );
}

function Card({ asset, column, onNavigate, shownTags }: { asset: Asset; column: BoardColumn; onNavigate: (path: string) => void; shownTags: string[] }) {
  const alsoIn = column.key.startsWith("tag:") ? (asset.tags ?? []).filter((t) => t !== column.label && shownTags.includes(t)) : [];
  return (
    <a
      href={`/portal/assets/${asset.id}`}
      onClick={(e) => {
        e.preventDefault();
        onNavigate(`/assets/${asset.id}`);
      }}
      className="block rounded-md border bg-background px-2.5 py-2 text-sm shadow-xs hover:border-primary/50"
    >
      <span className="block truncate font-medium">{asset.name}</span>
      {asset.status?.value === "deprecated" && asset.status.note ? (
        <span className="block truncate text-xs text-muted-foreground">{asset.status.note}</span>
      ) : (
        <span className="block truncate text-xs text-muted-foreground">
          {asset.owner_email} · {shortDate(asset.updated_at)}
        </span>
      )}
      <span className="mt-1 flex flex-wrap gap-1">
        {asset.verification && <Badge variant="secondary">Verified</Badge>}
        {alsoIn.length > 0 && <span className="text-xs text-muted-foreground">also in {alsoIn.join(", ")}</span>}
      </span>
    </a>
  );
}

function PhoneSection({ column, startOpen, onNavigate, shownTags }: { column: BoardColumn; startOpen: boolean; onNavigate: (path: string) => void; shownTags: string[] }) {
  const [open, setOpen] = useState(startOpen);
  return (
    <section aria-label={column.label} className="rounded-lg border">
      <button type="button" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="flex min-h-11 w-full items-center justify-between px-3 text-sm font-semibold">
        <span>{column.label}</span>
        <span className="flex items-center gap-1 text-muted-foreground">
          {column.count}
          {open ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
        </span>
      </button>
      {open && (
        <div className="px-2 pb-2">
          <Cards column={column} onNavigate={onNavigate} shownTags={shownTags} />
        </div>
      )}
    </section>
  );
}
