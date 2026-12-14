import { useEffect, useMemo, useState } from "react";
import { ChevronRight } from "lucide-react";
import { useSiteDeployments, useSiteReleases, type Site, type SiteRelease } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useSiteTypechecks, type TypecheckSummary } from "@/api/portal/hooks/siteTypecheck";
import { day, orderedEnvironments, when } from "./siteFormat";
import { TypecheckBadge } from "./SiteTypecheck";
import { branchSource, changeFrom, keptByLabel } from "./releaseFormat";

const ALL = "_:all";
const FIND_WAIT_MS = 300;

/** The columns of a release row at desktop width; at phone width a row is a card. */
const ROW = "grid grid-cols-[3.5rem_minmax(0,1fr)] gap-x-4 gap-y-2 @2xl:grid-cols-[4rem_minmax(0,1fr)_9rem_10rem_9rem_1.25rem]";

// SiteReleasesTab is every release (#2559, #2895): one row each, the whole row
// opening its page, with its note cut to two lines, what it changed from the
// release before it, who published it and when, and what keeps it from the
// daily cleanup (#2602). A removed release stays listed, dimmed, as history,
// and opens nothing.
export function SiteReleasesTab({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const [typed, setTyped] = useState("");
  const [find, setFind] = useState("");
  const [env, setEnv] = useState(ALL);
  useEffect(() => {
    const t = setTimeout(() => setFind(typed.trim()), FIND_WAIT_MS);
    return () => clearTimeout(t);
  }, [typed]);
  const { data, isLoading, error } = useSiteReleases(site.name, find);
  const served = useServedIn(site.name, env);
  const releases = useMemo(() => (data?.releases ?? []).filter((r) => !served || served.has(r.number)), [data, served]);
  const checks = useSiteTypechecks(site.name, site.permissions.manage).data?.releases ?? {};
  const narrowed = find !== "" || env !== ALL;
  return (
    <SectionCard
      title="Releases"
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Select value={env} onValueChange={setEnv}>
            <SelectTrigger className="w-44" aria-label="Show">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All releases</SelectItem>
              {orderedEnvironments(site.environments).map((e) => (
                <SelectItem key={e.name} value={e.name}>
                  Served in {e.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input className="w-56" placeholder="Find in notes or files" aria-label="Find a release" value={typed} onChange={(e) => setTyped(e.target.value)} />
        </div>
      }
    >
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      ) : isLoading ? (
        <p className="text-sm text-muted-foreground">Loading…</p>
      ) : releases.length === 0 ? (
        <p className="text-sm text-muted-foreground">{narrowed ? "No release matches." : "No releases yet. Publish the first one from Environments."}</p>
      ) : (
        <div className="space-y-3">
          <div className="@container" data-testid="release-list">
            <div className={`${ROW} hidden border-b px-3 py-2 text-xs font-medium text-muted-foreground @2xl:grid`} aria-hidden>
              <div>Release</div>
              <div>Note</div>
              <div>Changes</div>
              <div>Published</div>
              <div>Kept by</div>
              <div />
            </div>
            {releases.map((r) => (
              <ReleaseRow key={r.id} site={site.name} release={r} check={site.permissions.manage ? checks[String(r.number)] : undefined} onNavigate={onNavigate} />
            ))}
          </div>
          <p className="text-xs text-muted-foreground">
            Changes count the files added, changed and deleted since the release before it. Open a release for its files, where it has served and what keeps it.
            {releases.some((r) => r.pruned) && " A dimmed release was removed by the daily cleanup after no environment kept it: it stays listed as history, and can’t be opened, promoted or rolled back to."}
          </p>
        </div>
      )}
    </SectionCard>
  );
}

/** useServedIn is the releases an environment has served, from its moves; undefined for every release. */
function useServedIn(site: string, env: string): Set<number> | undefined {
  const { data } = useSiteDeployments(site, env === ALL ? "" : env);
  return useMemo(() => {
    if (env === ALL || !data) return undefined;
    return new Set(data.deployments.flatMap((d) => [d.to_release, d.from_release]).filter((n) => n > 0));
  }, [env, data]);
}

function ReleaseRow({ site, release: r, check, onNavigate }: { site: string; release: SiteRelease; check?: TypecheckSummary; onNavigate: (path: string) => void }) {
  const path = `/sites/${encodeURIComponent(site)}/releases/${r.number}`;
  const cells = (
    <>
      <div className="flex flex-col items-start gap-1.5">
        <span className={`text-lg font-semibold ${r.pruned ? "" : "text-primary"}`}>{r.number}</span>
        {r.served_in.map((e) => (
          <Badge key={e} variant="info">
            {e}
          </Badge>
        ))}
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        <span className="line-clamp-2 break-words text-sm" data-testid="release-note">
          {r.note || <span className="text-muted-foreground">No note</span>}
        </span>
        <ReleaseSource source={r.source} />
        {check && (
          <span className="pt-0.5">
            <TypecheckBadge summary={check} />
          </span>
        )}
      </div>
      <div className="col-start-2 @2xl:col-start-auto">
        <Changes release={r} />
      </div>
      <div className="col-start-2 flex flex-col text-sm @2xl:col-start-auto" data-testid="release-published">
        <span>{when(r.created_at)}</span>
        <span className="break-all text-xs text-muted-foreground">{r.created_by}</span>
      </div>
      <div className="col-start-2 flex flex-wrap content-start gap-1 @2xl:col-start-auto">
        <KeptBy release={r} />
      </div>
      <div className="hidden @2xl:block">{!r.pruned && <ChevronRight className="mt-1 h-4 w-4 text-muted-foreground" aria-hidden />}</div>
    </>
  );
  const box = `${ROW} border-b px-3 py-3.5`;
  if (r.pruned) {
    return (
      <div data-testid={`release-${r.number}`} className={`${box} opacity-60`}>
        {cells}
      </div>
    );
  }
  return (
    <a
      href={`/portal${path}`}
      data-testid={`release-${r.number}`}
      aria-label={`Release ${r.number}${r.note ? `: ${r.note.slice(0, 80)}` : ""}`}
      className={`${box} text-foreground no-underline hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}
      onClick={(e) => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        onNavigate(path);
      }}
    >
      {cells}
    </a>
  );
}

/** ReleaseSource is where a release came from: a branch of the site, said in words, or what was published. */
function ReleaseSource({ source }: { source: string }) {
  const from = branchSource(source);
  if (from) {
    return (
      <span className="break-words text-xs text-muted-foreground">
        From branch {from.branch}, release {from.release}
      </span>
    );
  }
  return <span className="break-all font-mono text-xs text-muted-foreground">{source}</span>;
}

/** Changes is what a release changed from the one numbered before it. */
function Changes({ release: r }: { release: SiteRelease }) {
  const c = r.changes;
  return (
    <div className="flex flex-col gap-0.5" data-testid="release-changes-count">
      {c ? (
        <span className="text-sm tabular-nums">
          <span className="text-emerald-700 dark:text-emerald-300">+{c.added}</span>
          {"  "}
          <span className="text-blue-700 dark:text-blue-300">~{c.changed}</span>
          {"  "}
          <span className="text-red-700 dark:text-red-300">−{c.removed}</span>
        </span>
      ) : (
        <span className="text-sm">—</span>
      )}
      <span className="text-xs text-muted-foreground">{changeFrom(r)}</span>
    </div>
  );
}

function KeptBy({ release: r }: { release: SiteRelease }) {
  if (r.pruned) {
    return (
      <Badge variant="muted" data-testid="release-removed">
        Removed{r.pruned_at ? ` ${day(r.pruned_at)}` : ""}
      </Badge>
    );
  }
  if (r.kept_by.length === 0) return <span className="text-xs text-muted-foreground">None · removed at the next cleanup</span>;
  return (
    <>
      {r.kept_by.map((k) => (
        <Badge key={k} variant="muted">
          {keptByLabel(k)}
        </Badge>
      ))}
    </>
  );
}
