import { useState } from "react";
import { useSite, useSiteTeamGrants } from "@/api/portal/hooks/sites";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { TeamGrantDialog, accessLine } from "@/pages/sites/SiteTeams";

// A linked site's access for the project's team, on the project's Sites
// section (#2910). The team grants are read by someone who manages the
// site; for anyone else the request is refused and the line is not shown.

/** SiteAccessLine says what the team's grant on a site gives, or offers Share with the team. */
export function SiteAccessLine({
  site,
  project,
}: {
  site: string;
  project: string;
}) {
  const { data, isError } = useSiteTeamGrants(site);
  const [sharing, setSharing] = useState(false);
  if (isError || !data) return null;
  const grant = (data.grants ?? []).find((g) => g.project_id === project);
  const offers = !grant && (data.projects ?? []).some((p) => p.id === project);
  return (
    <div
      className="text-xs text-muted-foreground"
      data-testid={`site-access-${site}`}
    >
      Site access: {accessLine(grant)}
      {offers && (
        <>
          {" · "}
          <button
            type="button"
            className="text-primary hover:underline"
            onClick={() => setSharing(true)}
          >
            Share with the team
          </button>
        </>
      )}
      {sharing && (
        <ShareWithTeam
          site={site}
          project={project}
          onClose={() => setSharing(false)}
        />
      )}
    </div>
  );
}

function ShareWithTeam({
  site,
  project,
  onClose,
}: {
  site: string;
  project: string;
  onClose: () => void;
}) {
  const { data } = useSite(site);
  if (!data) return null;
  return <TeamGrantDialog site={data} project={project} onClose={onClose} />;
}

/** UnlinkSiteDialog asks before a site is unlinked, saying when the team's access goes with it. */
/**
 * UnlinkItemDialog asks before one linked item other than a site leaves the
 * project: the item itself stays where it is.
 */
export function UnlinkItemDialog({
  name,
  projectName,
  onConfirm,
  onClose,
}: {
  name: string;
  projectName: string;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            Remove {name} from {projectName}?
          </DialogTitle>
          <DialogDescription>
            {name} stays where it is; only its link to this project is removed.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={onConfirm}>
            Remove
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function UnlinkSiteDialog({
  site,
  project,
  projectName,
  onConfirm,
  onClose,
}: {
  site: string;
  project: string;
  projectName: string;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const { data } = useSiteTeamGrants(site);
  const grant = data?.grants.find((g) => g.project_id === project);
  const n = grant?.people_count ?? 0;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            Unlink {site} from {projectName}?
          </DialogTitle>
          <DialogDescription>
            {grant
              ? `The site's access for this team is removed too: the ${n} ${n === 1 ? "person" : "people"} on the team lose the ${grant.level === "manage" ? "manage and view" : "view"} access it gives them. Their own grants on the site stay.`
              : "The site stays where it is; only the link to this project is removed."}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={onConfirm}>
            {grant ? "Unlink and remove access" : "Unlink"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
