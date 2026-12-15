import { useState } from "react";
import {
  canChange,
  copyable,
  useAddBranchRedirects,
  useBranchCheck,
  useCopyIntoBranch,
  useLeavePageGone,
  useSite,
  type BranchChange,
  type BranchCheck,
  type MissingPage,
  type Site,
  type SiteBranch,
} from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Failure, PortalLink, SiteLink } from "./SiteParts";
import { FileChangeDialog } from "./SiteReleaseChanges";
import { BranchSteps } from "./SiteBranchSteps";
import { HERE_LABEL, THERE_LABEL } from "./branchFormat";
import { plural } from "./releaseFormat";
import { bareAddress, day, errorText } from "./siteFormat";

const CHANGE_ROW = "grid grid-cols-1 gap-x-4 gap-y-1 @2xl:grid-cols-[minmax(0,1.6fr)_minmax(0,0.8fr)_minmax(0,1fr)_minmax(0,1.6fr)] @2xl:items-center";
const PAGE_ROW = "grid grid-cols-1 gap-x-4 gap-y-2 @2xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_9rem] @2xl:items-center";

// SiteBranchReleaseTab is what stands between a branch and its original
// (#2893): the files the original changed since the branch started, the pages
// it serves that the branch does not answer, and, once the branch ended, what
// became of it.
export function SiteBranchReleaseTab({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const b = site.branch;
  if (!b) return null;
  if (b.status === "released") return <ReleasedCard branch={b} onNavigate={onNavigate} />;
  if (b.status === "closed") return <ClosedCard branch={b} />;
  return <Checks site={site} branch={b} onNavigate={onNavigate} />;
}

function Checks({ site, branch, onNavigate }: { site: Site; branch: SiteBranch; onNavigate: (path: string) => void }) {
  const { data, isLoading, error } = useBranchCheck(site.name);
  const original = useSite(branch.original).data;
  if (isLoading) return <p className="text-sm text-muted-foreground">Comparing with {branch.original}…</p>;
  if (error || !data) {
    return (
      <Alert variant="destructive" data-testid="branch-check-error">
        <AlertDescription>{error?.message ?? "This branch could not be compared."}</AlertDescription>
      </Alert>
    );
  }
  const managesOriginal = original?.permissions.manage === true;
  return (
    <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
      <div className="min-w-0 flex-1 space-y-4">
        <ChangesCard site={site.name} check={data} canDiff={managesOriginal} canCopy={managesOriginal && canChange(site)} onNavigate={onNavigate} />
        {/* A new release of the branch starts the typed redirects over. */}
        <MissingCard key={data.branch_release} site={site.name} check={data} address={bareAddress(original?.addresses[data.original_environment] ?? "")} />
      </div>
      <div className="lg:w-72 lg:shrink-0">
        <BranchSteps check={data} />
      </div>
    </div>
  );
}

/** changesRange is which of the original's releases are compared: "Releases 83 to 86, since Oct 14, 2026". */
function changesRange(c: BranchCheck): string {
  const since = `since ${day(c.started_at)}`;
  if (c.original_release <= c.start_release) return `Nothing released ${since}`;
  if (c.original_release === c.start_release + 1) return `Release ${c.original_release}, ${since}`;
  return `Releases ${c.start_release + 1} to ${c.original_release}, ${since}`;
}

interface ChangesCardProps {
  site: string;
  check: BranchCheck;
  canDiff: boolean;
  /** canCopy is true for someone who manages both sites, on an open branch. */
  canCopy: boolean;
  onNavigate: (path: string) => void;
}

function ChangesCard({ site, check: c, canDiff, canCopy, onNavigate }: ChangesCardProps) {
  const [viewing, setViewing] = useState<string | null>(null);
  const [replacing, setReplacing] = useState<string | null>(null);
  const copy = useCopyIntoBranch(site);
  const [busy, setBusy] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const left = c.changes.filter(copyable).length;
  const run = (key: string, body: { paths?: string[]; all_unchanged?: boolean; replace?: boolean }) => {
    setFailure(null);
    setDone(null);
    setBusy(key);
    copy.mutate(body, {
      onSuccess: (r) => {
        const n = r.copied.length + r.removed.length;
        setDone(`Copied ${plural(n, "file")} into release ${r.release} of this branch.`);
        setReplacing(null);
      },
      onError: (e) => {
        setFailure(errorText(e, "The files could not be copied"));
        setReplacing(null);
      },
      onSettled: () => setBusy(null),
    });
  };
  const action = <ChangesAction range={changesRange(c)} left={canCopy ? left : 0} busy={busy} onCopyAll={() => run("*", { all_unchanged: true })} />;
  return (
    <SectionCard title={`Changes on ${c.original}`} action={action}>
      <div className="space-y-3">
        {c.changes.length === 0 ? (
          <p className="text-sm text-muted-foreground">No files changed on {c.original} since this branch started.</p>
        ) : (
          <>
            <p className="text-sm text-muted-foreground">
              Releasing this branch replaces these files with this branch&apos;s. Copy the changes you want to keep first.{canCopy && " A copy goes into this branch's dev as a new release."}
            </p>
            <div className="@container" data-testid="branch-changes">
              <div className={`${CHANGE_ROW} hidden border-b px-3 py-2 text-xs font-medium text-muted-foreground @2xl:grid`} aria-hidden>
                <div>File</div>
                <div>On {c.original}</div>
                <div>In this branch</div>
                <div />
              </div>
              {c.changes.map((x) => (
                <ChangeRow
                  key={x.path}
                  change={x}
                  original={c.original}
                  onCompare={canDiff && x.there === "changed" && c.start_release > 0 ? () => setViewing(x.path) : undefined}
                  copying={busy === x.path}
                  onCopy={canCopy ? () => (x.here === "changed" ? setReplacing(x.path) : run(x.path, { paths: [x.path] })) : undefined}
                  disabled={busy !== null}
                />
              ))}
            </div>
            {c.changes_total > c.changes.length && <p className="text-xs text-muted-foreground">The first {c.changes.length} of {plural(c.changes_total, "file")}.</p>}
            {done && (
              <p className="text-xs text-muted-foreground" role="status">
                {done}
              </p>
            )}
            <Failure text={failure} testId="branch-copy-error" />
          </>
        )}
        {c.dev_release && (
          <p className="text-sm text-muted-foreground">
            {c.original}&apos;s dev serves <PortalLink path={`/sites/${encodeURIComponent(c.original)}/releases/${c.dev_release}`} text={`release ${c.dev_release}`} onNavigate={onNavigate} />, which is not promoted and not compared
            here. Releasing this branch replaces it in dev.
          </p>
        )}
      </div>
      {viewing && <FileChangeDialog site={c.original} path={viewing} from={c.start_release} to={c.original_release} onClose={() => setViewing(null)} />}
      {replacing && (
        <ReplaceDialog
          path={replacing}
          original={c.original}
          pending={busy === replacing}
          onReplace={() => run(replacing, { paths: [replacing], replace: true })}
          onClose={() => setReplacing(null)}
        />
      )}
    </SectionCard>
  );
}

/** ChangesAction is the card's header: which releases are compared, and copying every file the branch did not change. */
function ChangesAction({ range, left, busy, onCopyAll }: { range: string; left: number; busy: string | null; onCopyAll: () => void }) {
  return (
    <span className="flex flex-wrap items-center gap-2.5">
      <span className="text-xs text-muted-foreground">{range}</span>
      {left > 0 && (
        <Button size="sm" disabled={busy !== null} onClick={onCopyAll}>
          {busy === "*" ? "Copying…" : `Copy all ${left} not changed here`}
        </Button>
      )}
    </span>
  );
}

/** copyLabel is a row's copy action: the original's file in, out, or over the branch's. */
function copyLabel(x: BranchChange, original: string): string | null {
  if (x.here === "same") return null;
  if (x.here === "changed") return `Replace with ${original}'s`;
  if (x.there === "removed") return "Remove from branch";
  return "Copy to branch";
}

interface ChangeRowProps {
  change: BranchChange;
  original: string;
  onCompare?: () => void;
  onCopy?: () => void;
  copying: boolean;
  disabled: boolean;
}

function ChangeRow({ change: x, original, onCompare, onCopy, copying, disabled }: ChangeRowProps) {
  const attention = x.here !== "same";
  const label = onCopy ? copyLabel(x, original) : null;
  return (
    <div className={`${CHANGE_ROW} border-b px-3 py-2.5 text-sm`} data-testid={`branch-change-${x.path}`}>
      <div className="break-all font-mono">{x.path}</div>
      <div>
        <span className="text-muted-foreground @2xl:hidden">On {original}: </span>
        {THERE_LABEL[x.there]}
      </div>
      <div>
        <span className="text-muted-foreground @2xl:hidden">In this branch: </span>
        <Badge variant={attention ? "warning" : "muted"}>{HERE_LABEL[x.here]}</Badge>
      </div>
      <div className="flex flex-wrap gap-1.5 @2xl:justify-end">
        {onCompare && (
          <Button size="sm" variant="ghost" aria-label={`Compare ${x.path}`} onClick={onCompare}>
            Compare
          </Button>
        )}
        {label && (
          <Button size="sm" variant="outline" aria-label={`${label}: ${x.path}`} disabled={disabled} onClick={onCopy}>
            {copying ? "Copying…" : label}
          </Button>
        )}
      </div>
    </div>
  );
}

function ReplaceDialog({ path, original, pending, onReplace, onClose }: { path: string; original: string; pending: boolean; onReplace: () => void; onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Replace {path} in this branch?</DialogTitle>
        </DialogHeader>
        <p className="text-sm">
          This branch changed {path} too. Its version will be replaced with {original}&apos;s current one. You can see both with Compare first.
        </p>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={onReplace} disabled={pending}>
            Replace
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function MissingCard({ site, check: c, address }: { site: string; check: BranchCheck; address: string }) {
  const add = useAddBranchRedirects(site);
  const leave = useLeavePageGone(site);
  const [typed, setTyped] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState<string | null>(null);
  const target = (p: MissingPage) => typed[p.page] ?? p.redirect_to;
  const ready = c.missing_pages.filter((p) => !p.left_gone && target(p).trim() !== "").map((p) => ({ page: p.page, to: target(p).trim() }));
  const submit = () => {
    setFailure(null);
    add.mutate(ready, { onError: (e) => setFailure(errorText(e, "The redirects could not be added")) });
  };
  const toggle = (page: string, left_gone: boolean) => {
    setFailure(null);
    leave.mutate({ page, left_gone }, { onError: (e) => setFailure(errorText(e, "This could not be saved")) });
  };
  if (c.missing_pages.length === 0) {
    return (
      <SectionCard title="Missing pages">
        <p className="text-sm text-muted-foreground">This branch has a page or a redirect for every page of {c.original}.</p>
      </SectionCard>
    );
  }
  return (
    <SectionCard
      title="Missing pages"
      action={
        c.branch_release > 0 && (
          <Button size="sm" onClick={submit} disabled={ready.length === 0 || add.isPending}>
            {add.isPending ? "Adding…" : `Add ${plural(ready.length, "redirect")}`}
          </Button>
        )
      }
    >
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">
          {c.original} serves these pages and this branch has no page or redirect for them. People and search engines following old links would get Not Found. Redirects are added to this branch&apos;s dev.
        </p>
        <div className="@container" data-testid="branch-missing">
          <div className={`${PAGE_ROW} hidden border-b px-3 py-2 text-xs font-medium text-muted-foreground @2xl:grid`} aria-hidden>
            <div>Page on {address || c.original}</div>
            <div>Redirect to</div>
            <div />
          </div>
          {c.missing_pages.map((p) => (
            <div key={p.page} className={`${PAGE_ROW} border-b px-3 py-2.5 text-sm`} data-testid={`missing-${p.page}`}>
              <div className="break-all font-mono">{p.page}</div>
              <div className="flex items-center gap-2">
                <Input
                  className="h-8 font-mono"
                  aria-label={`Redirect ${p.page} to`}
                  placeholder="/another-page/"
                  disabled={p.left_gone}
                  value={p.left_gone ? "" : target(p)}
                  onChange={(e) => setTyped((t) => ({ ...t, [p.page]: e.target.value }))}
                />
                {!p.left_gone && p.redirect_to !== "" && target(p) === p.redirect_to && <span className="text-xs text-muted-foreground">suggested</span>}
              </div>
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={p.left_gone} disabled={leave.isPending} aria-label={`Leave ${p.page} gone`} onChange={(e) => toggle(p.page, e.target.checked)} />
                Leave it gone
              </label>
            </div>
          ))}
        </div>
        {c.missing_total > c.missing_pages.length && <p className="text-xs text-muted-foreground">The first {c.missing_pages.length} of {plural(c.missing_total, "page")}.</p>}
        <Failure text={failure} />
      </div>
    </SectionCard>
  );
}

function ReleasedCard({ branch: b, onNavigate }: { branch: SiteBranch; onNavigate: (path: string) => void }) {
  return (
    <SectionCard title="Released">
      <div className="space-y-2 text-sm" data-testid="branch-released">
        <p>
          Release {b.released} of this branch became{" "}
          <PortalLink path={`/sites/${encodeURIComponent(b.original)}/releases/${b.original_release}`} text={`release ${b.original_release} of ${b.original}`} onNavigate={onNavigate} />
          {b.ended_at ? ` on ${day(b.ended_at)}` : ""}, landing in its dev.
        </p>
        <p className="text-muted-foreground">
          To undo it, roll back <SiteLink name={b.original} onNavigate={onNavigate} />. This site stays as it was at release, for reference.
        </p>
      </div>
    </SectionCard>
  );
}

function ClosedCard({ branch: b }: { branch: SiteBranch }) {
  return (
    <SectionCard title="Closed">
      <div className="space-y-2 text-sm" data-testid="branch-closed">
        <p>
          {b.ended_by} closed this branch{b.ended_at ? ` on ${day(b.ended_at)}` : ""} without releasing it. {b.original} was not changed.
        </p>
        <p className="text-muted-foreground">Its files and releases are kept until the site is deleted.</p>
      </div>
    </SectionCard>
  );
}
