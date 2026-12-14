import { useState } from "react";
import { canChange, useCloseBranch, useSite, type Site, type SiteBranch } from "@/api/portal/hooks/sites";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Failure, SiteLink } from "./SiteParts";
import { ReleaseBranchDialog } from "./SiteBranchReleaseDialog";
import { startedFrom } from "./branchFormat";
import { day, errorText } from "./siteFormat";

/** bannerNote is how the branch stands, under what it started from. */
function bannerNote(b: SiteBranch, manage: boolean): string {
  const on = b.ended_at ? ` on ${day(b.ended_at)}` : "";
  if (b.status === "released") return `Released into ${b.original}${on}. This site is read-only.`;
  if (b.status === "closed") return `Closed${on}. This site is read-only.`;
  return `Publishing to ${b.original} goes on as usual.${manage ? " The Release tab compares this branch with it as it is now." : ""}`;
}

/** What the banner has open: closing the branch, or releasing it into the original given. */
type BranchDialog = "close" | Site;

// BranchBanner says which site this one is a branch of, and releases or closes
// it (#2893).
export function BranchBanner({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const b = site.branch;
  const [dialog, setDialog] = useState<BranchDialog | null>(null);
  if (!b) return null;
  const shut = () => setDialog(null);
  return (
    <div className="space-y-3 rounded-lg border bg-muted/40 p-4" data-testid="branch-banner">
      <div className="min-w-0 space-y-1">
        <p className="text-sm font-medium">
          Branch of <SiteLink name={b.original} onNavigate={onNavigate} />, started from {startedFrom(b)} on {day(b.created_at)}
        </p>
        <p className="text-sm text-muted-foreground">{bannerNote(b, site.permissions.manage)}</p>
      </div>
      {canChange(site) && <BranchActions name={b.original} onOpen={setDialog} />}
      {/* Here and not beside the buttons, which go once the branch is released. */}
      {dialog === "close" && <CloseBranchDialog site={site} original={b.original} onClose={shut} />}
      {dialog !== null && dialog !== "close" && <ReleaseBranchDialog site={site} original={dialog} onClose={shut} onNavigate={onNavigate} />}
    </div>
  );
}

// BranchActions releases or closes an open branch. Releasing takes someone who
// manages both sites; anyone else is told whom to ask.
function BranchActions({ name, onOpen }: { name: string; onOpen: (d: BranchDialog) => void }) {
  const original = useSite(name).data;
  const mayRelease = original?.permissions.manage === true;
  return (
    <>
      {original && !mayRelease && (
        <p className="text-sm text-muted-foreground">
          Only people who manage {name} can release into it. Ask {original.owner_email}.
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={() => onOpen("close")}>
          Close branch
        </Button>
        {mayRelease && (
          <Button size="sm" onClick={() => onOpen(original)}>
            Release into {name}
          </Button>
        )}
      </div>
    </>
  );
}

function CloseBranchDialog({ site, original, onClose }: { site: Site; original: string; onClose: () => void }) {
  const close = useCloseBranch(site.name);
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () => {
    setFailure(null);
    close.mutate(undefined, { onSuccess: onClose, onError: (e) => setFailure(errorText(e, "The branch could not be closed")) });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Close {site.name}?</DialogTitle>
        </DialogHeader>
        <div className="space-y-3 text-sm">
          <p>
            The branch becomes read-only and can&apos;t be opened again. {original} is not changed.
          </p>
          <p>Its files and releases are kept until the site is deleted.</p>
          <Failure text={failure} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={close.isPending}>
            Close branch
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
