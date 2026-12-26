import { useState } from "react";
import { CircleCheck, GitBranch, Upload } from "lucide-react";

import { useBranchCheck, type BranchCheck, type BranchReleased } from "@/api/sites/branches";
import { DEV, environmentOf, mayChange, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { toRelease, toSite, wordsOf, type Navigate } from "../words";
import { FilesStep } from "./FilesStep";
import { isOpen, stillOpen, useKeptFiles } from "./openItems";
import { PagesStep } from "./PagesStep";
import { ReleaseBranchSheet } from "./ReleaseBranchSheet";
import { Step } from "./Step";
import { Waiting } from "./Waiting";

/** What changed in the original since the branch started, the addresses the branch lost, and the release (#3394). */
export function ReleaseBranchPage({ site, onNavigate }: SitePageProps) {
  const [released, setReleased] = useState<BranchReleased | null>(null);
  const branch = site.branch;
  if (!branch) return null;
  return (
    <>
      {branch.status === "open" ? <OpenBranch site={site} onNavigate={onNavigate} onReleased={setReleased} /> : <Ended site={site} onNavigate={onNavigate} />}
      {released && <ReleasedSheet of={released} onClose={() => setReleased(null)} onNavigate={onNavigate} />}
    </>
  );
}

function Ended({ site, onNavigate }: { site: Site; onNavigate: Navigate }) {
  const b = site.branch!;
  const by = <><PersonName email={b.ended_by} />{b.ended_at && <>, <When at={b.ended_at} /></>}</>;
  const original = b.original ?? "the site it came from";
  if (b.status !== "released") {
    return <Say icon={GitBranch} title="This branch was closed" actions={<Button type="button" variant="outline" onClick={() => onNavigate(toSite(site.name, "/files"))}>Open the files</Button>}>It was closed by {by}. It was not released into {original}. The files can still be read.</Say>;
  }
  const open = b.original && b.released ? <Button type="button" wrap onClick={() => onNavigate(toRelease(b.original!, b.released!))}>Open release {sayCount(b.released)} of {b.original}</Button> : undefined;
  return <Say icon={CircleCheck} title={`Released as release ${sayCount(b.released ?? 0)} of ${original}`} actions={open}>It was released by {by}. The files can still be read.</Say>;
}

function OpenBranch({ site, onNavigate, onReleased }: { site: Site; onNavigate: Navigate; onReleased: (r: BranchReleased) => void }) {
  const ask = useSiteDialog();
  const original = site.branch!.original ?? "the site it came from";
  const has = Boolean(environmentOf(site, DEV)?.release);
  const read = useBranchCheck(site.name, has);
  if (!has) {
    const publish = mayChange(site) && <Button type="button" onClick={() => ask({ kind: "publish" })}><Upload aria-hidden />Publish files…</Button>;
    return <Say icon={Upload} title="This branch has no release yet" actions={publish || undefined}>Publish your files to dev of the branch first. Then you can compare it with {original} and release it.</Say>;
  }
  if (read.data) return <Steps site={site} check={read.data} onNavigate={onNavigate} onReleased={onReleased} />;
  if (read.isError) return <NotLoaded what={`The comparison with ${original}`} still={wordsOf(read.error)} onRetry={() => void read.refetch()} />;
  return <Loading label={`Comparing the branch with ${original}`}><LoadingRows rows={8} /></Loading>;
}

function Steps({ site, check, onNavigate, onReleased }: { site: Site; check: BranchCheck; onNavigate: Navigate; onReleased: (r: BranchReleased) => void }) {
  const [sending, setSending] = useState(false);
  const kept = useKeptFiles(check);
  const may = mayChange(site) && check.can_release;
  const files = check.changes.filter((c) => isOpen(c, kept.paths)).length;
  const left = stillOpen(check, kept.paths);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-2">
        <FilesStep site={site} check={check} kept={kept} may={may} onNavigate={onNavigate} />
        <PagesStep site={site} check={check} may={mayChange(site)} />
      </div>
      <Step number={3} title={`Release into ${check.original}`} id="release-step">
        <p>The files of the branch become a new release in dev of {check.original}. Visitors see the release after you promote it to prod.</p>
        {left && <p className="text-muted-foreground">Still open: {left}. You can release without them.</p>}
        <Waiting check={check} />
        {may
          ? <div><Button type="button" wrap variant={files > 0 ? "outline" : "default"} onClick={() => setSending(true)}>Release into {check.original}…</Button></div>
          : <p>Only people who can manage {check.original} can release this branch. Ask <PersonName email={check.original_owner} />.</p>}
      </Step>
      {sending && <ReleaseBranchSheet site={site} check={check} kept={kept.paths} onClose={() => setSending(false)} onReleased={(r) => { setSending(false); onReleased(r); }} />}
    </div>
  );
}

function ReleasedSheet({ of: r, onClose, onNavigate }: { of: BranchReleased; onClose: () => void; onNavigate: Navigate }) {
  const open = () => {
    onClose();
    onNavigate(toRelease(r.original, r.release));
  };
  return (
    <Sheet open kind="small" onClose={onClose} title={`Release ${sayCount(r.release)} is in dev of ${r.original}`} about="The branch can no longer be changed." footer={<><Button type="button" variant="outline" onClick={onClose}>Close</Button><Button type="button" onClick={open}>Open release {sayCount(r.release)}</Button></>}>
      <p>Check the pages in dev. Then promote the release to prod, so that visitors see it. To go back, roll back dev of {r.original} to the release before.</p>
    </Sheet>
  );
}
