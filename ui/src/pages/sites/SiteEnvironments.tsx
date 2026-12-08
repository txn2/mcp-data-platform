import { useState } from "react";
import { ArrowRight, CircleHelp, Lock, TriangleAlert } from "lucide-react";
import {
  DEV_ENVIRONMENT,
  PROD_ENVIRONMENT,
  answersAnyone,
  placeChoices,
  useApprovalForSite,
  usePromoteSite,
  useSetDomainAccess,
  useSiteAccess,
  type Site,
  type SiteAccessList,
  type SiteEnvironment,
} from "@/api/portal/hooks/sites";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useAuthStore } from "@/stores/auth";
import { EnvironmentDialogs, type EnvDialog } from "./SiteEnvironmentDialogs";
import { EnvironmentMenu } from "./SiteEnvironmentMenu";
import { StatusBadge, StatusBlock } from "./SiteStatus";
import { AccessBadge, AddressAccess, AddressLink, ApplicationLink, EVERYONE_INTERNAL, Failure, ShareChip, grantName, grantOpens } from "./SiteParts";
import { PublishBanner } from "./SitePublishJob";
import { KeptLine } from "./SiteRetention";
import { bareAddress, cardAddresses, errorText, orderedEnvironments, when } from "./siteFormat";
import { SiteTile, tilePlaceholder } from "./SiteTile";

const EXPLAINER_KEY = "sites.explainer.hidden";

function readHidden(): boolean {
  try {
    return window.localStorage.getItem(EXPLAINER_KEY) === "1";
  } catch {
    return false;
  }
}

function writeHidden(hidden: boolean) {
  try {
    if (hidden) window.localStorage.setItem(EXPLAINER_KEY, "1");
    else window.localStorage.removeItem(EXPLAINER_KEY);
  } catch {
    // A browser that keeps nothing shows the explainer again next time.
  }
}

// SiteEnvironmentsTab is each environment in the site's stored order, the order
// a release is promoted in, one step at a time (#2604, #2617): agents and the
// people who manage the site change dev, people use the environments a release
// is promoted to, and each one says where it answers and who can open it.
export function SiteEnvironmentsTab({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const [dialog, setDialog] = useState<EnvDialog>(null);
  const [hidden, setHidden] = useState(readHidden);
  const canEdit = site.permissions.manage;
  const access = useSiteAccess(site.name, canEdit).data;
  const envs = orderedEnvironments(site.environments);
  const hide = (h: boolean) => {
    writeHidden(h);
    setHidden(h);
  };
  return (
    <>
      <ApprovalBanners site={site} onNavigate={onNavigate} />
      <PublishBanner site={site} onShow={(id) => setDialog({ kind: "job", id })} />
      <AddressNote site={site} />
      <Guide site={site} canEdit={canEdit} hidden={hidden} onHide={hide} />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">Environments</h3>
        {canEdit && <HeaderActions site={site} onAct={setDialog} />}
      </div>
      {envs.length === 0 && (
        <div className="rounded border border-dashed p-6 text-center">
          <p className="font-medium">No environment to show</p>
          <p className="text-xs text-muted-foreground">None of {site.name}'s environments is open to you. Ask the person who sent you the link to share one.</p>
        </div>
      )}
      <div className="flex flex-col gap-2 lg:flex-row lg:items-stretch" data-testid="environment-flow">
        {envs.map((e, i) => (
          <div key={e.name} className="flex min-w-0 flex-1 flex-col gap-2 lg:flex-row lg:items-stretch">
            {i > 0 && (
              <div className="flex items-center justify-center text-muted-foreground" aria-hidden>
                <ArrowRight className="h-5 w-5 rotate-90 lg:rotate-0" />
              </div>
            )}
            <EnvironmentCard site={site} env={e} access={access} canEdit={canEdit} movable={canMove(site, e.name)} onAct={setDialog} onNavigate={onNavigate} />
          </div>
        ))}
      </div>
      <EnvironmentDialogs site={site} dialog={dialog} onClose={() => setDialog(null)} onNavigate={onNavigate} />
    </>
  );
}

function Guide({ site, canEdit, hidden, onHide }: { site: Site; canEdit: boolean; hidden: boolean; onHide: (h: boolean) => void }) {
  if (!canEdit) {
    return <p className="text-sm text-muted-foreground">These are the environments of {site.name} shared with you. Open one at its address; you sign in with your platform account.</p>;
  }
  if (hidden) {
    return (
      <button type="button" className="inline-flex w-fit items-center gap-1 text-sm text-primary hover:underline" onClick={() => onHide(false)}>
        <CircleHelp className="h-4 w-4" aria-hidden />
        How this site works
      </button>
    );
  }
  return <Explainer site={site} onHide={() => onHide(true)} />;
}

function HeaderActions({ site, onAct }: { site: Site; onAct: (d: EnvDialog) => void }) {
  return (
    <div className="flex flex-wrap gap-2">
      {site.permissions.own && (
        <Button size="sm" variant="outline" onClick={() => onAct({ kind: "main" })}>
          Main address
        </Button>
      )}
      <Button size="sm" variant="outline" onClick={() => onAct({ kind: "domain" })}>
        Add domain
      </Button>
      <Button size="sm" variant="outline" onClick={() => onAct({ kind: "new" })}>
        New environment
      </Button>
    </div>
  );
}

const STEPS: [string, string][] = [
  [
    "Publish makes a release in dev",
    "Publish turns files into a new release and serves it in dev. It's the only way a release is made. Editing files and agents change dev too, and nothing else. dev is the working copy: only the people who manage this site can open it, unless you share it.",
  ],
  [
    "Promote moves a release, unchanged",
    "Promote makes no new release and sends no files. It moves the release the environment before serves to the next one, left to right, so what people use is exactly what was checked before it. Roll back returns an environment to a release it served before.",
  ],
  [
    "Only a domain you make public opens for anyone",
    "Every address on the pages domain asks for a sign-in and opens for whoever the environment is shared with. Add a domain and make it public to open that one domain to anyone.",
  ],
];

/** Whether an environment can move: one between dev and prod with another place to go. */
function canMove(site: Site, name: string): boolean {
  if (name === DEV_ENVIRONMENT || name === PROD_ENVIRONMENT) return false;
  const order = site.environments.map((e) => e.name);
  return placeChoices(order, name).length > 1;
}

/** The pages domain an environment's address is under, read from one of them. */
function pagesDomainOf(site: Site): string {
  const any = bareAddress(Object.values(site.pages_addresses ?? {}).find((a) => a.includes(`${site.name}--`)) ?? "");
  const dot = any.indexOf(".");
  return dot > 0 ? any.slice(dot + 1) : "";
}

function Explainer({ site, onHide }: { site: Site; onHide: () => void }) {
  const main = site.address ? bareAddress(site.address) : "";
  const domain = pagesDomainOf(site);
  return (
    <SectionCard
      title="How this site works"
      action={
        <Button size="sm" variant="ghost" onClick={onHide}>
          Hide
        </Button>
      }
    >
      <div className="space-y-4">
        <ol className="grid gap-4 md:grid-cols-3">
          {STEPS.map(([title, body], i) => (
            <li key={title} className="flex items-start gap-3">
              <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-primary/10 text-sm font-semibold text-primary" aria-hidden>
                {i + 1}
              </span>
              <div className="space-y-1">
                <p className="font-medium">{title}</p>
                <p className="text-sm text-muted-foreground">{body}</p>
              </div>
            </li>
          ))}
        </ol>
        <div className="grid gap-3 border-t pt-3 md:grid-cols-2">
          <p className="text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Addresses. </span>
            {main ? (
              <>
                The main address, <span className="break-all font-mono">{main}</span>, serves the one environment you choose (prod on a new site).{" "}
              </>
            ) : (
              <>No environment holds the main address, so it answers Not found. </>
            )}
            {domain && (
              <>
                Every environment also answers at <span className="break-all font-mono">{site.name}--</span>
                <span className="font-mono italic">environment</span>
                <span className="break-all font-mono">.{domain}</span>, and at any domain added to it. Each of these asks for a sign-in, except a domain you make public.
              </>
            )}
          </p>
          <p className="text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Inside a private environment. </span>
            The site can ask who signed in and run its endpoints as that person, so it can decide for itself which pages each of them sees.
          </p>
        </div>
      </div>
    </SectionCard>
  );
}

/** UsedBy names the application an environment is a part of (#2735), or nothing. */
function UsedBy({ env, onNavigate }: { env: SiteEnvironment; onNavigate: (path: string) => void }) {
  if (!env.application) return null;
  return (
    <p className="text-xs text-muted-foreground" data-testid={`env-application-${env.name}`}>
      Used by the application <ApplicationLink name={env.application.name} onNavigate={onNavigate} />
    </p>
  );
}

// EnvironmentBadges are an environment card's access and settings badges.
function EnvironmentBadges({ env }: { env: SiteEnvironment }) {
  return (
    <>
      <AccessBadge env={env} />
      {env.access === "application" && <Badge variant="info">Application sign-in</Badge>}
    </>
  );
}

function EnvironmentCard({
  site,
  env,
  access,
  canEdit,
  movable,
  onAct,
  onNavigate,
}: {
  site: Site;
  env: SiteEnvironment;
  access?: SiteAccessList;
  canEdit: boolean;
  movable: boolean;
  onAct: (d: EnvDialog) => void;
  onNavigate: (path: string) => void;
}) {
  const working = env.name === DEV_ENVIRONMENT;
  const fixed = working ? "Always first" : env.name === PROD_ENVIRONMENT ? "Always last" : "";
  return (
    <section className={`flex min-w-0 flex-1 flex-col gap-3 rounded-xl border bg-card p-4 shadow-sm ${working ? "border-primary/45" : ""}`} aria-label={env.name} data-testid={`env-${env.name}`}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="text-base font-semibold">{env.name}</p>
          <p className="text-xs text-muted-foreground">{working ? "Working copy" : "Changes by Promote and Roll back"}</p>
          <UsedBy env={env} onNavigate={onNavigate} />
        </div>
        <div className="flex flex-wrap justify-end gap-2">
          <StatusBadge env={env} />
          <EnvironmentBadges env={env} />
        </div>
      </div>
      <StatusBlock site={site} env={env} canEdit={canEdit} />
      <EnvironmentTile site={site} env={env} />
      <p className="text-sm" data-testid={`env-release-rule-${env.name}`}>
        {releaseRule(env)}
      </p>
      <Release env={env} />
      <Addresses site={site} env={env} />
      <WhoCanOpen site={site} env={env} access={access} />
      {canEdit && <KeptLine env={env} />}
      {fixed && (
        <p className="flex items-center gap-1 text-xs text-muted-foreground" data-testid={`fixed-${env.name}`}>
          <Lock className="h-3 w-3" aria-hidden />
          {fixed}
        </p>
      )}
      {canEdit && <CardActions env={env} movable={movable} onAct={onAct} />}
    </section>
  );
}

// EnvironmentTile is the environment's tile and where it was drawn from (#2658).
function EnvironmentTile({ site, env }: { site: Site; env: SiteEnvironment }) {
  return (
    <>
      <SiteTile site={site} env={env} size="card" />
      {!tilePlaceholder(site, env) && (
        <p className="text-xs text-muted-foreground" data-testid={`tile-source-${env.name}`}>
          Drawn from {bareAddress(site.pages_addresses[env.name] ?? "")} at release {env.release}
        </p>
      )}
    </>
  );
}

function Release({ env }: { env: SiteEnvironment }) {
  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">Release</p>
      {env.release > 0 ? (
        <>
          <Badge variant="info">{env.release}</Badge>
          <p className="text-xs text-muted-foreground">
            Moved {when(env.updated_at)}
            {env.updated_by ? ` by ${env.updated_by}` : ""}
          </p>
        </>
      ) : (
        <p className="text-sm text-muted-foreground">None yet</p>
      )}
    </div>
  );
}

// Addresses lists where an environment answers (#2607): the address people use
// first, a domain before the pages address, and the rest muted after it.
function Addresses({ site, env }: { site: Site; env: SiteEnvironment }) {
  const list = cardAddresses(site, env.name);
  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">Addresses</p>
      {list.map((a, i) => (
        <div key={a.text} className="flex flex-wrap items-center gap-1.5">
          <AddressLink href={a.href} text={a.text} muted={i > 0} />
          <Badge variant="muted">{a.tag}</Badge>
          <AddressAccess isPublic={a.public} />
        </div>
      ))}
      {list.length === 0 && <p className="text-sm text-muted-foreground">No address</p>}
    </div>
  );
}

// AddressNote says why the environments have no pages address (#2611): the
// server's reason under a title naming the site.
function AddressNote({ site }: { site: Site }) {
  if (!site.address_note) return null;
  return (
    <Alert variant="warning" data-testid="address-note">
      <TriangleAlert aria-hidden />
      <AlertTitle>The environments of {site.name} have no pages address</AlertTitle>
      <AlertDescription>{site.address_note}</AlertDescription>
    </Alert>
  );
}

/** Who may release into an environment (#2938), as one sentence. */
function releaseRule(env: SiteEnvironment): string {
  if (env.requires_approval) return "Only people may release here. A promotion by someone who is not an administrator waits in Approvals.";
  if (env.who_may_release === "anyone") return "Anyone who manages this site may release here, agents and scripts included.";
  return "Only people may release here. An agent asks, and a person answers.";
}

/** Who opens an environment's private addresses, as one sentence. */
function privateSentence(shared: boolean, open: boolean, managers: number): string {
  const who = shared ? "The people who manage this site, administrators, and:" : managersSentence(managers);
  return open ? `Everywhere else, after a sign-in: ${who.charAt(0).toLowerCase()}${who.slice(1)}` : who;
}

function managersSentence(n: number): string {
  if (n === 0) return "The owner and administrators.";
  if (n === 1) return "The owner, the person who manages this site and administrators.";
  return `The owner, the ${n} people who manage this site and administrators.`;
}

// WhoCanOpen says, in words, who an environment opens for (#2619): anyone at a
// public domain, and everywhere else the people and personas it is shared with,
// after they sign in.
function WhoCanOpen({ site, env, access }: { site: Site; env: SiteEnvironment; access?: SiteAccessList }) {
  const grants = access?.grants ?? [];
  const shared = grants.filter((g) => grantOpens(g, env.name));
  const any = shared.length > 0 || env.internal_view;
  const open = answersAnyone(env);
  const privately = privateSentence(any, open, grants.filter((g) => g.level === "manage").length);
  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">Who can open it</p>
      {open && (
        <p className="text-sm">
          Anyone at <span className="break-all font-mono text-[13px]">{env.public_domains.join(", ")}</span>, with no sign-in.
        </p>
      )}
      <p className="text-sm">{privately}</p>
      {any && (
        <div className="flex flex-wrap gap-1.5">
          {env.internal_view && <ShareChip label={EVERYONE_INTERNAL} kind="internal" />}
          {shared.map((g) => (
            <ShareChip key={grantName(g)} label={grantName(g)} kind={g.persona ? "persona" : "person"} />
          ))}
        </div>
      )}
      {!any && access && site.permissions.manage && <p className="text-xs text-muted-foreground">Not shared with anyone else.</p>}
    </div>
  );
}

function CardActions({ env, movable, onAct }: { env: SiteEnvironment; movable: boolean; onAct: (d: EnvDialog) => void }) {
  const working = env.name === DEV_ENVIRONMENT;
  return (
    <div className="mt-auto flex flex-wrap gap-2 border-t pt-3">
      {working ? (
        <Button size="sm" onClick={() => onAct({ kind: "publish" })}>
          Publish
        </Button>
      ) : (
        <Button size="sm" variant="outline" onClick={() => onAct({ kind: "promote", env })}>
          Promote
        </Button>
      )}
      <Button size="sm" variant="outline" disabled={env.release === 0} onClick={() => onAct({ kind: "rollback", env })}>
        Roll back
      </Button>
      <Button size="sm" variant="outline" onClick={() => onAct({ kind: "share", env })}>
        Share
      </Button>
      {movable && (
        <Button size="sm" variant="outline" onClick={() => onAct({ kind: "move", env })}>
          Move
        </Button>
      )}
      <Button size="sm" variant="outline" onClick={() => onAct({ kind: "settings", env })}>
        Settings
      </Button>
      <EnvironmentMenu env={env} onAct={(kind) => onAct({ kind, env })} />
    </div>
  );
}

// ApprovalBanners says where each request that needs approval stands: a
// promote, or making a domain public.
function ApprovalBanners({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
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
