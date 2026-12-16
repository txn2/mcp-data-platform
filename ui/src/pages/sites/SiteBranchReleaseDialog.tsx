import { useState } from "react";
import { DEV_ENVIRONMENT, useBranchCheck, useReleaseBranch, RELEASE_PAGE_MAX, useSiteReleases, type BranchReleased, type Site } from "@/api/portal/hooks/sites";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { Failure } from "./SiteParts";
import { changesSummary, missingSummary } from "./branchFormat";
import { bareAddress, day, errorText } from "./siteFormat";

const releaseOf = (site: Site, env: string) => site.environments.find((e) => e.name === env)?.release ?? 0;

/** releaseSteps is what a release does, in order, for the release the original's becomes. */
function releaseSteps(original: Site, next: string): string[] {
  const steps = [`Its files and redirects become ${next} of ${original.name}, in dev.`];
  const prod = releaseOf(original, "prod");
  const at = bareAddress(original.addresses.prod ?? "") || "prod";
  if (prod) steps.push(`${at} keeps serving release ${prod} until you promote ${next} to prod.`);
  steps.push("This branch becomes read-only.");
  return steps;
}

// ReleaseBranchDialog releases one of a branch's releases into its original:
// what happens, what the checks found, and a note for the original's release.
export function ReleaseBranchDialog({ site, original, onClose, onNavigate }: { site: Site; original: Site; onClose: () => void; onNavigate: (path: string) => void }) {
  const last = useSiteReleases(original.name).data?.releases.reduce((n, r) => Math.max(n, r.number), 0);
  const release = useReleaseBranch(site.name);
  const dev = releaseOf(site, DEV_ENVIRONMENT);
  const [number, setNumber] = useState(String(dev));
  const [note, setNote] = useState("");
  const [done, setDone] = useState<BranchReleased | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () => {
    setFailure(null);
    release.mutate({ release: Number(number), note: note.trim() }, { onSuccess: setDone, onError: (e) => setFailure(errorText(e, "The branch could not be released")) });
  };
  if (done) return <ReleasedDialog done={done} onClose={onClose} onNavigate={onNavigate} />;
  const next = last === undefined ? "a new release" : `release ${last + 1}`;
  return (
    <Dialog open onOpenChange={(o) => !o && !release.isPending && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Release into {original.name}</DialogTitle>
        </DialogHeader>
        {dev === 0 ? (
          <p className="text-sm">{site.name} has no release yet. Publish its files first.</p>
        ) : (
          <div className="space-y-4">
            <ReleaseChoice site={site.name} dev={dev} value={number} onChange={setNumber} />
            <ol className="list-decimal space-y-1 pl-5 text-sm" data-testid="branch-release-steps">
              {releaseSteps(original, next).map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ol>
            <ChecksSummary site={site.name} />
            <div className="space-y-1">
              <Label htmlFor="branch-note">Note</Label>
              <Textarea id="branch-note" value={note} onChange={(e) => setNote(e.target.value)} />
            </div>
            <Failure text={failure} />
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={release.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={dev === 0 || release.isPending}>
            {release.isPending ? "Releasing…" : `Release into ${original.name}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** ReleaseChoice picks which of the branch's releases is released; the one its dev serves to begin with. */
function ReleaseChoice({ site, dev, value, onChange }: { site: string; dev: number; value: string; onChange: (v: string) => void }) {
  const releases = (useSiteReleases(site, { limit: RELEASE_PAGE_MAX }).data?.releases ?? []).filter((r) => !r.pruned);
  return (
    <div className="space-y-1">
      <Label htmlFor="branch-release">Release of this branch</Label>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger id="branch-release">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {releases.map((r) => (
            <SelectItem key={r.number} value={String(r.number)}>
              {[`Release ${r.number}`, r.number === dev ? "dev" : "", day(r.created_at)].filter(Boolean).join(", ")}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

/** ChecksSummary is what the checks on the Release tab found, in a line each. */
function ChecksSummary({ site }: { site: string }) {
  const check = useBranchCheck(site).data;
  if (!check) return null;
  return (
    <div className="space-y-1 rounded border p-3 text-sm" data-testid="branch-release-checks">
      <p className="font-medium">Checks of release {check.branch_release}</p>
      <p>{changesSummary(check)}</p>
      <p>{missingSummary(check)}</p>
      {check.dev_release && (
        <p>
          {check.original}&apos;s dev serves release {check.dev_release}, not promoted yet. This release replaces it in dev.
        </p>
      )}
    </div>
  );
}

function ReleasedDialog({ done, onClose, onNavigate }: { done: BranchReleased; onClose: () => void; onNavigate: (path: string) => void }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            Release {done.release} of {done.original} is in dev
          </DialogTitle>
        </DialogHeader>
        <p className="text-sm">Look at it in dev, then promote it when people should see it.</p>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Done
          </Button>
          <Button
            onClick={() => {
              onClose();
              onNavigate(`/sites/${encodeURIComponent(done.original)}/releases/${done.release}`);
            }}
          >
            Open release {done.release}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
