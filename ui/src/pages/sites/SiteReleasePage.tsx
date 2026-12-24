import { useMemo, useState } from "react";
import { goBack } from "@/lib/goBack";
import { Globe } from "lucide-react";
import { canChange, useSite, useSiteRelease, RELEASE_PAGE_MAX, useSiteReleases, previousEnvironment, type Site, type SiteEnvironment, type SiteFile, type SiteReleaseDetail } from "@/api/portal/hooks/sites";
import { useSiteTypechecks, type TypecheckSummary } from "@/api/portal/hooks/siteTypecheck";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ComparePages } from "./SiteComparePages";
import { ChangesFrom } from "./SiteReleaseChanges";
import { ReleaseWarnings } from "./SiteReleaseWarnings";
import { ReleaseMoves } from "./SiteReleaseMoves";
import { SiteLink } from "./SiteParts";
import { PromoteDialog } from "./SitePromote";
import { SiteTypecheckCard, typecheckBadge } from "./SiteTypecheck";
import { day, envOpenUrl, fileRoute, formatBytes, when } from "./siteFormat";
import { branchSource, changedFigure, filesFigure, keptByLabel, plural, sizeFigure, type ReleaseFigure } from "./releaseFormat";

const PAGE = 50;

function compressed(f: SiteFile): string {
  const parts = [f.gzip_size ? `gzip ${formatBytes(f.gzip_size)}` : "", f.brotli_size ? `brotli ${formatBytes(f.brotli_size)}` : ""].filter(Boolean);
  return parts.join(", ") || "Not compressed";
}

// SiteReleasePage is one release (#2559, #2895): who published it and what it
// is based on, its size and what it changed from the release before it, its
// note in full, every move that put it into an environment or took it out,
// and its files. It lists what the release holds and shows none of it: a
// release is never rendered inside the portal's origin. A removed release
// keeps its figures and history, and offers no files, changes or actions.
export function SiteReleasePage({ site, number, onNavigate }: { site: string; number: number; onNavigate: (path: string) => void }) {
  const { data, isLoading, error } = useSiteRelease(site, number);
  const owner = useSite(site).data;
  const compare = useCompare(site, number, owner);
  const back = () => goBack(onNavigate, `/sites/${encodeURIComponent(site)}/releases`);
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (error || !data) return <ReleaseFailure site={site} number={number} message={error?.message} onBack={back} />;
  const manage = owner?.permissions.manage === true;
  return (
    <div className="space-y-4">
      <ReleaseHeader site={site} release={data} owner={owner} onBack={back} compare={compare} onNavigate={onNavigate} />
      {data.pruned && <RemovedNote release={data} />}
      <ReleaseFigures site={site} release={data} manage={manage} />
      <ReleaseWarnings site={site} release={data} onNavigate={onNavigate} />
      <ReleaseNote note={data.note} />
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        <ReleaseMoves release={data} owner={owner} />
        <ReleaseDetails site={site} release={data} onNavigate={onNavigate} />
      </div>
      {!data.pruned && <LiveRelease site={site} number={number} release={data} from={compare.value} manage={manage} onNavigate={onNavigate} />}
    </div>
  );
}

/** RemovedNote says the daily cleanup removed a release's files (#2602), and when. */
function RemovedNote({ release: r }: { release: SiteReleaseDetail }) {
  return (
    <Alert data-testid="release-removed">
      <AlertDescription>
        Release {r.number} was removed{r.pruned_at ? ` on ${day(r.pruned_at)}` : ""} by the daily cleanup, because no environment keeps it any longer. Its record stays as history; its files are gone, so it can’t be opened,
        promoted or rolled back to.
      </AlertDescription>
    </Alert>
  );
}

/** ReleaseNote is the note in full, its line breaks kept. */
function ReleaseNote({ note }: { note: string }) {
  return (
    <SectionCard title="Note">
      <p className="whitespace-pre-line break-words text-sm leading-6" data-testid="release-note-full">
        {note || <span className="text-muted-foreground">This release has no note.</span>}
      </p>
    </SectionCard>
  );
}

/** ReleaseHeader is the release's title, the environments serving it, and what can be done with it. */
function ReleaseHeader({ site, release: data, owner, onBack, compare, onNavigate }: { site: string; release: SiteReleaseDetail; owner?: Site; onBack: () => void; onNavigate: (path: string) => void; compare: { choices: CompareChoice[]; value: number; onChange: (n: number) => void } }) {
  const live = !data.pruned;
  return (
    <PageHeader
      backLabel={site}
      onBack={onBack}
      icon={Globe}
      title={`Release ${data.number}`}
      subtitle={<Byline release={data} onNavigate={onNavigate} />}
      actions={
        <div className="flex flex-wrap items-center gap-2">
          {data.served_in.map((e) => (
            <Badge key={e} variant="info">
              Serving in {e}
            </Badge>
          ))}
          {!live && <Badge variant="muted">Removed{data.pruned_at ? ` ${day(data.pruned_at)}` : ""}</Badge>}
          {live && owner && <ReleaseActions owner={owner} release={data} manage={canChange(owner)} />}
          {live && compare.choices.length > 0 && <CompareWith {...compare} />}
        </div>
      }
    />
  );
}

/** Byline is "Published <when> by <who> · <source> · based on release M" (or "published whole"). */
function Byline({ release: r, onNavigate }: { release: SiteReleaseDetail; onNavigate: (path: string) => void }) {
  const from = branchSource(r.source);
  return (
    <span data-testid="release-byline">
      Published {when(r.created_at)} by {r.created_by}
      {from ? (
        <>
          {" · From branch "}
          <SiteLink name={from.branch} onNavigate={onNavigate} /> release {from.release}
        </>
      ) : r.source ? (
        ` · ${r.source}`
      ) : (
        ""
      )}{" "}
      · {r.base ? `based on release ${r.base}` : "published whole"}
    </span>
  );
}

// ReleaseActions opens the release where it serves and promotes it one step
// on, from each environment serving it, for someone who manages the site.
// Comparing is the Changes card's own choice.
function ReleaseActions({ owner, release: r, manage }: { owner: Site; release: SiteReleaseDetail; manage: boolean }) {
  const [target, setTarget] = useState<SiteEnvironment | null>(null);
  const opens = r.served_in.map((e) => ({ env: e, href: envOpenUrl(owner, e) })).filter((o) => o.href);
  const targets = manage ? owner.environments.filter((e) => previousEnvironment(owner, e.name)?.release === r.number && e.release !== r.number) : [];
  return (
    <>
      {opens.map((o) => (
        <Button key={o.env} size="sm" variant="outline" asChild>
          <a href={o.href} target="_blank" rel="noreferrer">
            Open in {o.env}
          </a>
        </Button>
      ))}
      {targets.map((t) => (
        <Button key={t.name} size="sm" onClick={() => setTarget(t)}>
          Promote to {t.name}
        </Button>
      ))}
      {target && <PromoteDialog site={owner} target={target} onClose={() => setTarget(null)} />}
    </>
  );
}

/** One of the four figures at the top of a release's page. */
function Figure({ label, value, sub, testid }: { label: string; value: string; sub: string; testid: string }) {
  return (
    <div className="flex flex-col gap-1 rounded-xl border bg-card p-4" data-testid={testid}>
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="text-2xl font-semibold">{value}</span>
      <span className="text-xs text-muted-foreground">{sub}</span>
    </div>
  );
}

function ReleaseFigures({ site, release: r, manage }: { site: string; release: SiteReleaseDetail; manage: boolean }) {
  const check = useSiteTypechecks(site, manage).data?.releases?.[String(r.number)];
  return (
    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <Figure testid="figure-files" {...filesFigure(r)} />
      <Figure testid="figure-size" {...sizeFigure(r)} />
      <Figure testid="figure-changed" {...changedFigure(r)} />
      <Figure testid="figure-typecheck" {...typecheckFigure(manage, check)} />
    </div>
  );
}

/** typecheckFigure is a release's newest type check, or why there is none to show. */
function typecheckFigure(manage: boolean, check?: TypecheckSummary): ReleaseFigure {
  const label = "Type check";
  if (!manage) return { label, value: "—", sub: "Shown to the site’s managers" };
  if (!check) return { label, value: "Not checked", sub: "No type check ran on this release" };
  return { label, value: typecheckBadge(check.status, check.errors).label, sub: check.status === "errors" ? "See the type check below" : "The newest check of this release" };
}

function ReleaseDetails({ site, release: r, onNavigate }: { site: string; release: SiteReleaseDetail; onNavigate: (path: string) => void }) {
  const kept = r.pruned ? `Nothing: removed${r.pruned_at ? ` ${day(r.pruned_at)}` : ""}` : r.kept_by.length === 0 ? "Nothing: removed at the next cleanup" : r.kept_by.map(keptByLabel).join(", ");
  const has404 = r.files.some((f) => f.path === "404.html");
  return (
    <SectionCard title="Details">
      <dl className="grid grid-cols-[7.5rem_minmax(0,1fr)] gap-x-3 gap-y-2 text-sm" data-testid="release-details">
        <dt className="text-xs text-muted-foreground">Kept by</dt>
        <dd>{kept}</dd>
        <dt className="text-xs text-muted-foreground">Based on</dt>
        <dd>
          {r.base ? (
            <a
              href={`/portal/sites/${encodeURIComponent(site)}/releases/${r.base}`}
              className="text-primary hover:underline"
              onClick={(e) => {
                if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                e.preventDefault();
                onNavigate(`/sites/${encodeURIComponent(site)}/releases/${r.base}`);
              }}
            >
              Release {r.base}
            </a>
          ) : (
            "None (published whole)"
          )}
        </dd>
        <dt className="text-xs text-muted-foreground">Source</dt>
        <dd className="break-all font-mono text-xs">{r.source || "—"}</dd>
        <dt className="text-xs text-muted-foreground">Redirects</dt>
        <dd>{r.redirects.length === 0 ? "None" : plural(r.redirects.length, "redirect")}</dd>
        <dt className="text-xs text-muted-foreground">Published by</dt>
        <dd className="break-all">{r.created_by}</dd>
        {has404 && (
          <>
            <dt className="text-xs text-muted-foreground">Not found page</dt>
            <dd className="font-mono text-xs">404.html</dd>
          </>
        )}
      </dl>
    </SectionCard>
  );
}

/** CompareWith chooses the release the Changes card compares this one with. */
function CompareWith({ choices, value, onChange }: { choices: CompareChoice[]; value: number; onChange: (n: number) => void }) {
  return (
    <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
      <SelectTrigger className="h-9 w-60" aria-label="Compare with">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {choices.map((c) => (
          <SelectItem key={c.number} value={String(c.number)}>
            Compare with {c.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

// LiveRelease is what only a release with its files has: the type check, the
// changes from the release chosen to compare with, the files and redirects.
function LiveRelease({ site, number, release: data, from, manage, onNavigate }: { site: string; number: number; release: SiteReleaseDetail; from: number; manage: boolean; onNavigate: (path: string) => void }) {
  const before = useSiteRelease(site, from, from > 0).data;
  const title = from === number - 1 && data.base !== from ? `Changes from release ${from} (the release before it)` : `Changes from release ${from}`;
  const changes = { site, from, to: number, title, sizes: before ? { before: before.files, after: data.files } : undefined };
  return (
    <>
      {manage && <SiteTypecheckCard site={site} release={number} canCheck onOpenFile={(path) => onNavigate(fileRoute(site, number, path))} />}
      {from > 0 && (manage ? <ComparePages key={from} {...changes} /> : <ChangesFrom {...changes} />)}
      <ReleaseFiles site={site} number={number} files={data.files} onNavigate={onNavigate} />
      <ReleaseRedirects release={data} />
    </>
  );
}

/** useCompare is the release a page compares with: the one chosen, else the first choice. */
function useCompare(site: string, number: number, owner?: Site): { choices: CompareChoice[]; value: number; onChange: (n: number) => void } {
  const choices = useCompareChoices(site, number, owner);
  const [picked, setPicked] = useState<number | null>(null);
  return { choices, value: picked ?? choices[0]?.number ?? 0, onChange: setPicked };
}

interface CompareChoice {
  number: number;
  label: string;
}

/**
 * useCompareChoices is what a release can be compared with: the release before
 * it, each environment's current release, then every other release with its
 * files, none twice.
 */
function useCompareChoices(site: string, number: number, owner?: Site): CompareChoice[] {
  const all = useSiteReleases(site, { limit: RELEASE_PAGE_MAX }).data?.releases;
  return useMemo(() => {
    const live = new Set((all ?? []).filter((r) => !r.pruned).map((r) => r.number));
    const out: CompareChoice[] = [];
    const add = (n: number, label: string) => {
      if (n > 0 && n !== number && (live.size === 0 || live.has(n)) && !out.some((c) => c.number === n)) out.push({ number: n, label });
    };
    add(number - 1, `release ${number - 1}`);
    for (const e of owner?.environments ?? []) add(e.release, `${e.name} (release ${e.release})`);
    for (const n of [...live].sort((a, b) => b - a)) add(n, `release ${n}`);
    return out;
  }, [all, number, owner]);
}

function ReleaseFiles({ site, number, files: all, onNavigate }: { site: string; number: number; files: SiteFile[]; onNavigate: (path: string) => void }) {
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const files = useMemo(() => all.filter((f) => f.path.includes(filter)), [all, filter]);
  const shown = files.slice(page * PAGE, (page + 1) * PAGE);
  return (
    <SectionCard
      title={`All ${all.length.toLocaleString()} files`}
      action={
        <Input
          className="max-w-xs"
          placeholder="Find a file"
          aria-label="Find a file"
          value={filter}
          onChange={(e) => {
            setFilter(e.target.value);
            setPage(0);
          }}
        />
      }
    >
      <div className="overflow-x-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Path</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>Size</TableHead>
              <TableHead>Compressed</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {shown.map((f) => (
              <TableRow key={f.path}>
                <TableCell className="whitespace-normal break-all font-mono text-sm">
                  <button type="button" className="text-left text-primary hover:underline" onClick={() => onNavigate(fileRoute(site, number, f.path))}>
                    {f.path}
                  </button>
                </TableCell>
                <TableCell>{f.content_type}</TableCell>
                <TableCell>{formatBytes(f.size)}</TableCell>
                <TableCell>{compressed(f)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <div className="mt-3 flex items-center justify-between">
        <span className="text-xs text-muted-foreground">
          Showing {shown.length} of {files.length}
        </span>
        <div className="flex gap-2">
          <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>
            Previous
          </Button>
          <Button size="sm" variant="outline" disabled={(page + 1) * PAGE >= files.length} onClick={() => setPage(page + 1)}>
            Next
          </Button>
        </div>
      </div>
    </SectionCard>
  );
}

function ReleaseRedirects({ release: data }: { release: SiteReleaseDetail }) {
  return (
    <SectionCard title="Redirects" action={<span className="text-xs text-muted-foreground">{data.redirects.length} from _redirects</span>}>
      {data.redirects.length === 0 ? (
        <p className="text-sm text-muted-foreground">This release has no redirects.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>From</TableHead>
              <TableHead>To</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.redirects.map((r) => (
              <TableRow key={r.from}>
                <TableCell className="whitespace-normal break-all font-mono text-sm">{r.from}</TableCell>
                <TableCell className="whitespace-normal break-all font-mono text-sm">{r.to}</TableCell>
                <TableCell>{r.status}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </SectionCard>
  );
}

function ReleaseFailure({ site, number, message, onBack }: { site: string; number: number; message?: string; onBack: () => void }) {
  return (
    <div className="space-y-4">
      <PageHeader backLabel={site} onBack={onBack} icon={Globe} title={`Release ${number}`} />
      <Alert variant="destructive">
        <AlertDescription>{message ?? "This release could not be loaded."}</AlertDescription>
      </Alert>
    </div>
  );
}
