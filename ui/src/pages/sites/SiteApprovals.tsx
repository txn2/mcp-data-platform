import { useState } from "react";
import { folderChanges, useApprovalForSite, usePromoteSite, useSetDomainAccess, type Site } from "@/api/portal/hooks/sites";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { fromAgent } from "@/pages/approvals/ApprovalViews";
import { useAuthStore } from "@/stores/auth";
import { Failure } from "./SiteParts";
import { errorText, when } from "./siteFormat";

// ApprovalBanners says where each request that needs approval stands: a
// promote, or making a domain public.
export function ApprovalBanners({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const requests = useApprovalForSite(site);
  const [failure, setFailure] = useState<string | null>(null);
  return (
    <>
      {requests.map((r) => (
        <ApprovalBanner key={r.id} site={site} request={r} onNavigate={onNavigate} onFail={setFailure} />
      ))}
      <Failure text={failure} />
    </>
  );
}

type SiteApproval = ApprovalRequest & { target: string };

function ApprovalBanner({ site, request: r, onNavigate, onFail }: { site: Site; request: SiteApproval; onNavigate: (path: string) => void; onFail: (t: string) => void }) {
  const email = useAuthStore((s) => s.user?.email ?? "");
  const mine = r.requester_email === email || site.permissions.manage;
  const publicReq = r.purpose === "site_public";
  if (r.purpose === "site_redirect") return <RedirectRequest site={site} request={r} mine={mine} onNavigate={onNavigate} />;
  if (r.purpose === "site_folder" || r.purpose === "site_application") return <SettingRequest request={r} mine={mine} onNavigate={onNavigate} />;
  if (r.status === "pending") return <Waiting request={r} publicReq={publicReq} onNavigate={onNavigate} />;
  if (r.status === "approved" && mine) {
    return publicReq ? <PublicApproved site={site} request={r} onFail={onFail} /> : <PromoteApproved site={site} request={r} onFail={onFail} />;
  }
  if (r.status !== "denied") return null;
  return <Rejected request={r} publicReq={publicReq} />;
}

function Rejected({ request: r, publicReq }: { request: SiteApproval; publicReq: boolean }) {
  return (
    <Alert variant="destructive" data-testid={publicReq ? "public-rejected" : "approval-rejected"}>
      <AlertTitle>{publicReq ? `Making the domain ${r.target} public was declined` : `Release ${r.version} was declined for ${r.target}`}</AlertTitle>
      <AlertDescription>
        Declined by {r.decided_by} on {when(r.decided_at ?? "")}
        {r.decision_comment ? `: "${r.decision_comment}"` : "."}
      </AlertDescription>
    </Alert>
  );
}

function Waiting({ request: r, publicReq, onNavigate }: { request: SiteApproval; publicReq: boolean; onNavigate: (path: string) => void }) {
  return (
    <Alert data-testid={publicReq ? "public-waiting" : "approval-waiting"}>
      <AlertTitle>{publicReq ? `Making the domain ${r.target} public is waiting for approval` : `Release ${r.version} is waiting for approval to serve ${r.target}`}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>
          Asked by {r.requester_email} on {when(r.created_at)}.{" "}
          {publicReq ? `${r.target} stays private until it is approved and you finish.` : `${r.target} keeps serving its release until this is approved and promoted.`}
        </span>
        <Button size="sm" variant="outline" onClick={() => onNavigate("/approvals")}>
          Open in Approvals
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function PromoteApproved({ site, request: r, onFail }: { site: Site; request: SiteApproval; onFail: (t: string) => void }) {
  const promote = usePromoteSite(site.name);
  const finish = () => promote.mutate({ to: r.target, release: r.version }, { onError: (e) => onFail(errorText(e, "The promote could not be finished")) });
  return (
    <Alert data-testid="approval-approved">
      <AlertTitle>
        Release {r.version} is approved for {r.target}
      </AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>
          Approved by {r.decided_by} on {when(r.decided_at ?? "")}. Nothing changes on {r.target} until you finish the promote.
        </span>
        <Button size="sm" onClick={finish} disabled={promote.isPending}>
          Finish promote
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function PublicApproved({ site, request: r, onFail }: { site: Site; request: SiteApproval; onFail: (t: string) => void }) {
  const set = useSetDomainAccess(site.name);
  const finish = () => set.mutate({ hostname: r.target, public: true }, { onError: (e) => onFail(errorText(e, "The domain could not be made public")) });
  return (
    <Alert data-testid="public-approved">
      <AlertTitle>Making the domain {r.target} public is approved</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>
          Approved by {r.decided_by} on {when(r.decided_at ?? "")}. Nothing changes on {r.target} until you finish.
        </span>
        <Button size="sm" onClick={finish} disabled={set.isPending}>
          Make {r.target} public
        </Button>
      </AlertDescription>
    </Alert>
  );
}

// RedirectRequest is where a redirect of an environment that requires approval
// stands (#2632): waiting, approved (redirect it again to apply it), or
// rejected. The target is the request's own, so approving one target never
// approves another.
function RedirectRequest({ site, request: r, mine, onNavigate }: { site: Site; request: SiteApproval; mine: boolean; onNavigate: (path: string) => void }) {
  const env = site.environments.find((e) => e.name === r.target);
  if (r.status === "pending") {
    return (
      <Alert data-testid="redirect-waiting">
        <AlertTitle>Redirecting {r.target} is waiting for approval</AlertTitle>
        <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
          <span>
            Asked by {r.requester_email} on {when(r.created_at)}. {r.target} keeps answering as it does until this is approved and you redirect it again.
          </span>
          <Button size="sm" variant="outline" onClick={() => onNavigate("/approvals")}>
            Open in Approvals
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  if (r.status === "approved" && mine && env) {
    return (
      <Alert data-testid="redirect-approved">
        <AlertTitle>Redirecting {r.target} is approved</AlertTitle>
        <AlertDescription>
          Approved by {r.decided_by} on {when(r.decided_at ?? "")}. Nothing changes on {r.target} until you redirect it again with the same target from its More menu.
        </AlertDescription>
      </Alert>
    );
  }
  if (r.status !== "denied") return null;
  return (
    <Alert variant="destructive" data-testid="redirect-rejected">
      <AlertTitle>Redirecting {r.target} was declined</AlertTitle>
      <AlertDescription>
        Declined by {r.decided_by} on {when(r.decided_at ?? "")}
        {r.decision_comment ? `: "${r.decision_comment}"` : "."}
      </AlertDescription>
    </Alert>
  );
}

/** What a request to change a setting asks for, as a sentence's subject. */
function settingAsked(r: SiteApproval): string {
  if (r.purpose === "site_application") return `Opening ${r.target} to the people its application signs in`;
  const prefixes = folderChanges(r.rendering).map((c) => c.prefix);
  return `Changing the ${prefixes.length === 1 ? "folder" : "folders"} behind ${prefixes.join(" and ")} in ${r.target}`;
}

// SettingRequest is where a request to change an environment's folders (#2956)
// or who signs in to it (#2878) stands.
function SettingRequest({ request: r, mine, onNavigate }: { request: SiteApproval; mine: boolean; onNavigate: (path: string) => void }) {
  const asked = settingAsked(r);
  if (r.status === "pending") {
    return (
      <Alert data-testid="setting-waiting">
        <AlertTitle>{asked} is waiting for approval</AlertTitle>
        <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
          <span>
            Asked by {fromAgent(r) ? "an agent for " : ""}
            {r.requester_email} on {when(r.created_at)}. {r.target} stays as it is until it is approved.
          </span>
          <Button size="sm" variant="outline" onClick={() => onNavigate("/approvals")}>
            Open in Approvals
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  if (r.status === "approved" && mine) {
    return (
      <Alert data-testid="setting-approved">
        <AlertTitle>{asked} is approved</AlertTitle>
        <AlertDescription>
          Approved by {r.decided_by} on {when(r.decided_at ?? "")}. Nothing changes until whoever asked makes the change again.
        </AlertDescription>
      </Alert>
    );
  }
  if (r.status !== "denied") return null;
  return (
    <Alert variant="destructive" data-testid="setting-rejected">
      <AlertTitle>{asked} was declined</AlertTitle>
      <AlertDescription>
        Declined by {r.decided_by} on {when(r.decided_at ?? "")}
        {r.decision_comment ? `: "${r.decision_comment}"` : "."}
      </AlertDescription>
    </Alert>
  );
}
