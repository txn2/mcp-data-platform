import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { useComparePages, usePageDiff, type DifferingLine, type PageChange, type PageChangeKind, type PagesComparison } from "@/api/portal/hooks/siteComparePages";
import type { SiteRedirect } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { plural } from "./releaseFormat";
import { ChangeDialog, useSizes, type ChangeSizes } from "./SiteReleaseChanges";
import { UnifiedDiff } from "./SiteDiff";

// ComparePages is what changed in the pages a release serves (#3571), for the
// people who manage the site: how many, then those that differ with their first
// differing lines, those added or removed, and those that differ in whitespace
// alone.

const DIFFERENT: PageChangeKind[] = ["different"];
const ADDED_REMOVED: PageChangeKind[] = ["added", "removed"];
const WHITESPACE: PageChangeKind[] = ["whitespace"];

interface Pair {
  site: string;
  from: number;
  to: number;
}

export function ComparePages({ site, from, to, title, sizes }: Pair & { title: string; sizes?: ChangeSizes }) {
  const pair = { site, from, to };
  const different = useComparePages(site, from, to, DIFFERENT);
  const [viewing, setViewing] = useState<string | null>(null);
  const first = different.data?.pages[0];
  return (
    <SectionCard title={title}>
      {different.error ? (
        <Failure error={different.error} />
      ) : !first ? (
        <p className="text-sm text-muted-foreground">Comparing…</p>
      ) : (
        <div className="space-y-5" data-testid="compare-pages">
          <Counts counts={first.counts} />
          {changedCount(first) === 0 && <p className="text-sm text-muted-foreground">Every page and file is the same in both releases.</p>}
          <Group {...pair} name="Different" changes={DIFFERENT} count={first.counts.different} sizes={sizes} onView={setViewing} />
          <Group {...pair} name="Added or removed" changes={ADDED_REMOVED} count={first.counts.added + first.counts.removed} sizes={sizes} onView={setViewing} />
          <Group {...pair} name="Whitespace only" changes={WHITESPACE} count={first.counts.whitespace} folded onView={setViewing} />
          <Redirects added={first.redirects_added} removed={first.redirects_removed} />
          {first.left_out && <p className="text-xs text-muted-foreground">Pages made from content records are not compared.</p>}
        </div>
      )}
      {viewing && <PageDialog {...pair} path={viewing} onClose={() => setViewing(null)} />}
    </SectionCard>
  );
}

function changedCount({ counts: c }: PagesComparison): number {
  return c.different + c.added + c.removed + c.whitespace;
}

function Failure({ error }: { error: Error }) {
  return (
    <Alert variant="destructive">
      <AlertDescription>{error.message}</AlertDescription>
    </Alert>
  );
}

const COUNTS: { kind: keyof PagesComparison["counts"]; label: string }[] = [
  { kind: "different", label: "Different" },
  { kind: "added", label: "Added" },
  { kind: "removed", label: "Removed" },
  { kind: "whitespace", label: "Whitespace only" },
  { kind: "identical", label: "Identical" },
];

function Counts({ counts }: { counts: PagesComparison["counts"] }) {
  return (
    <dl className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-5" data-testid="compare-counts">
      {COUNTS.map((c) => (
        <div key={c.kind}>
          <dt className="text-xs text-muted-foreground">{c.label}</dt>
          <dd className="text-lg font-semibold tabular-nums">{counts[c.kind].toLocaleString()}</dd>
        </div>
      ))}
    </dl>
  );
}

interface GroupProps extends Pair {
  name: string;
  changes: PageChangeKind[];
  count: number;
  sizes?: ChangeSizes;
  onView: (path: string) => void;
}

/** Group is one group of paths, its list read when it is open. */
function Group({ folded = false, ...group }: GroupProps & { folded?: boolean }) {
  const { name, count } = group;
  const [open, setOpen] = useState(!folded);
  if (count === 0) return null;
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <section aria-label={name}>
      <h3 className="text-sm font-medium">
        <button type="button" className="flex items-center gap-1" aria-expanded={open} onClick={() => setOpen(!open)}>
          <Chevron className="size-4 text-muted-foreground" aria-hidden />
          {name} <span className="font-normal text-muted-foreground">({count.toLocaleString()})</span>
        </button>
      </h3>
      {open && <GroupPaths {...group} />}
    </section>
  );
}

/** GroupPaths is a group's paths, a page at a time. */
function GroupPaths({ site, from, to, changes, count, sizes, onView }: GroupProps) {
  const list = useComparePages(site, from, to, changes);
  const sizeOf = useSizes(sizes);
  const rows = list.data?.pages.flatMap((p) => p.pages) ?? [];
  return (
    <div className="mt-2 space-y-2">
      {list.error && <Failure error={list.error} />}
      {list.isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      <ul className="divide-y rounded-md border empty:hidden">
        {rows.map((p) => (
          <PageRow key={p.path} page={p} size={sizeOf(p.path, p.change)} onView={onView} />
        ))}
      </ul>
      {list.hasNextPage && (
        <Button size="sm" variant="outline" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
          {list.isFetchingNextPage ? "Loading…" : `Load more (${plural(count - rows.length, "path")} left)`}
        </Button>
      )}
    </div>
  );
}

function PageRow({ page: p, size, onView }: { page: PageChange; size: string; onView: (path: string) => void }) {
  const viewable = !p.note && (p.change === "different" || p.change === "whitespace");
  return (
    <li className="space-y-2 p-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="min-w-0 flex-1 basis-48 break-all font-mono text-sm">{p.path}</span>
        {p.change === "added" && <Badge variant="success">Added</Badge>}
        {p.change === "removed" && <Badge variant="danger">Removed</Badge>}
        {size && <span className="text-xs text-muted-foreground">{size}</span>}
        {viewable && (
          <Button size="sm" variant="outline" aria-label={`View change to ${p.path}`} onClick={() => onView(p.path)}>
            View change
          </Button>
        )}
      </div>
      {p.excerpt && (
        <div className="overflow-hidden rounded border font-mono text-xs">
          <Lines lines={p.excerpt.from} sign="−" label="Before" className="bg-red-500/10 text-red-700 dark:text-red-300" />
          <Lines lines={p.excerpt.to} sign="+" label="After" className="bg-emerald-500/10 text-emerald-700 dark:text-emerald-300" />
        </div>
      )}
      {p.note && <p className="text-xs text-muted-foreground">{p.note}</p>}
    </li>
  );
}

function Lines({ lines, sign, label, className }: { lines: DifferingLine[]; sign: string; label: string; className: string }) {
  return lines.map((l) => (
    <div key={l.line} className={`flex gap-2 px-2 py-0.5 ${className}`}>
      <span className="shrink-0 select-none tabular-nums">
        <span aria-hidden>{sign}</span>
        <span className="sr-only">{label}, line</span> {l.line}
      </span>
      <span className="min-w-0 whitespace-pre-wrap break-all">{l.text}</span>
    </div>
  ));
}

function Redirects({ added, removed }: { added: SiteRedirect[]; removed: SiteRedirect[] }) {
  if (added.length + removed.length === 0) return null;
  const rows = [...added.map((r) => ({ r, label: "Added" as const })), ...removed.map((r) => ({ r, label: "Removed" as const }))];
  return (
    <section aria-label="Redirects">
      <h3 className="text-sm font-medium">
        Redirects <span className="font-normal text-muted-foreground">({rows.length.toLocaleString()})</span>
      </h3>
      <ul className="mt-2 max-h-80 divide-y overflow-auto rounded-md border">
        {rows.map(({ r, label }) => (
          <li key={label + r.from + r.to + r.status} className="flex flex-wrap items-center gap-x-3 gap-y-1 p-3">
            <span className="min-w-0 flex-1 basis-48 break-all font-mono text-sm">
              {r.from} → {r.to} ({r.status})
            </span>
            <Badge variant={label === "Added" ? "success" : "danger"}>{label}</Badge>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** PageDialog is one page's whole change, as each release serves it. */
function PageDialog({ site, from, to, path, onClose }: Pair & { path: string; onClose: () => void }) {
  const { data, error } = usePageDiff(site, from, to, path);
  return (
    <ChangeDialog title={`${path}, release ${from} to ${to}`} error={error} loading={!data} onClose={onClose}>
      {data?.change === "whitespace" && <p className="text-sm text-muted-foreground">Only whitespace differs.</p>}
      {data?.note ? <p className="text-sm text-muted-foreground">{data.note}</p> : <UnifiedDiff text={data?.diff ?? ""} />}
      {data?.truncated && <p className="text-xs text-muted-foreground">The change is longer than this. The first 256 KB is shown.</p>}
    </ChangeDialog>
  );
}
