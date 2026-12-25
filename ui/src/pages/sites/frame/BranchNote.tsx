import { mayChange, type Site, type SiteBranch } from "@/api/sites/site";
import { useBranchCheck } from "@/api/sites/branches";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { toSite, type Navigate } from "../words";
import { useSiteDialog } from "./dialogs";
import { PersonName } from "./SiteHead";

// A branch says so on each of its pages: what is changed here is not seen in
// the site it came from until it is released.

const FROM = { prod: "prod", dev: "dev", empty: "nothing" };

export function BranchNote({ site, releasing, onNavigate }: { site: Site; /** The page to release it is open. */ releasing: boolean; onNavigate: Navigate }) {
  const branch = site.branch;
  if (!branch) return null;
  const open = branch.original && <Button type="button" variant="link" wrap className="px-0" onClick={() => onNavigate(toSite(branch.original!))}>Open {branch.original}</Button>;
  if (branch.status !== "open") return <Ended branch={branch}>{open}</Ended>;
  return <Open site={site} branch={branch} releasing={releasing} onNavigate={onNavigate}>{open}</Open>;
}

const Original = ({ branch }: { branch: SiteBranch }) => <>{branch.original ?? "another site"}</>;

function Open({ site, branch, releasing, onNavigate, children }: { site: Site; branch: SiteBranch; releasing: boolean; onNavigate: Navigate; children: React.ReactNode }) {
  const ask = useSiteDialog();
  const change = mayChange(site);
  const check = useBranchCheck(site.name, change);
  const barred = check.data && !check.data.can_release;
  return (
    <Note tone="info" title={<>This is a branch of <Original branch={branch} />.</>}>
      <p>It started from {FROM[branch.started_from]}, <When at={branch.created_at} />. Changes made here are not visible in <Original branch={branch} /> until the branch is released.{barred && <> Only people who can manage <Original branch={branch} /> can release it. Ask <PersonName email={check.data!.original_owner} />.</>}</p>
      <div className="mt-1.5 flex flex-wrap items-center gap-2">
        {change && !barred && !releasing && <Button type="button" wrap onClick={() => onNavigate(toSite(site.name, "/release"))}>Release into <Original branch={branch} />…</Button>}
        {change && <Button type="button" variant="outline" onClick={() => ask({ kind: "close-branch" })}>Close the branch…</Button>}
        {children}
      </div>
    </Note>
  );
}

function Ended({ branch, children }: { branch: SiteBranch; children: React.ReactNode }) {
  const when = <>by <PersonName email={branch.ended_by} />{branch.ended_at && <>, <When at={branch.ended_at} /></>}</>;
  const released = branch.status === "released";
  return (
    <Note tone="info" title={released ? "This branch was released" : "This branch was closed"}>
      <p>{released ? <>As release {sayCount(branch.released ?? 0)} of <Original branch={branch} />, {when}. It can no longer be changed.</> : <>It was closed {when}. It was not released, and it can no longer be changed.</>}</p>
      {children && <div className="mt-1.5">{children}</div>}
    </Note>
  );
}
