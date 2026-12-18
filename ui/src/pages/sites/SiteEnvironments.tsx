import { useState } from "react";
import { ArrowRight, CircleHelp, Lock, TriangleAlert } from "lucide-react";
import {
  branchEnded,
  canChange,
  DEV_ENVIRONMENT,
  PROD_ENVIRONMENT,
  answersAnyone,
  placeChoices,
  useSiteAccess,
  type Site,
  type SiteAccessList,
  type SiteEnvironment,
} from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { EnvironmentDialogs, type EnvDialog } from "./SiteEnvironmentDialogs";
import { ApprovalBanners } from "./SiteApprovals";
import { ContentAlerts, FolderLines } from "./SiteContent";
import { EnvironmentMenu } from "./SiteEnvironmentMenu";
import { StatusBadge, StatusBlock } from "./SiteStatus";
import { AccessBadge, AddressAccess, AddressLink, ApplicationLink, EVERYONE_INTERNAL, ShareChip, grantName, grantOpens } from "./SiteParts";
import { PublishBanner } from "./SitePublishJob";
import { KeptLine } from "./SiteRetention";
import { bareAddress, cardAddresses, orderedEnvironments, when } from "./siteFormat";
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
  const [saved, setSaved] = useState("");
  const [hidden, setHidden] = useState(readHidden);
  const canEdit = canChange(site);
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
      <ContentAlerts site={site} onNavigate={onNavigate} />
      <AddressNote site={site} />
      <Guide site={site} canEdit={canEdit} hidden={hidden} onHide={hide} />
      {canEdit && <EditHere site={site} onPublish={() => setDialog({ kind: "publish" })} onNavigate={onNavigate} />}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">Environments</h3>
        {canEdit && <HeaderActions site={site} onAct={setDialog} />}
      </div>
      {saved && (
        <Alert variant="success" role="status" data-testid="folders-saved">
          <AlertDescription>{saved}</AlertDescription>
        </Alert>
      )}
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
      <EnvironmentDialogs site={site} dialog={dialog} onClose={() => setDialog(null)} onSaved={setSaved} onNavigate={onNavigate} />
    </>
  );
}

/** EDIT_HERE is where a site is changed, said once on its page (#3082). */
const EDIT_HERE = "You change this site here: ask an agent to edit dev, or edit its files in Files. Nothing needs to be downloaded first.";

// EditHere says where a site is changed; a site with no release yet gets a
// card that starts it either way.
function EditHere({ site, onPublish, onNavigate }: { site: Site; onPublish: () => void; onNavigate: (path: string) => void }) {
  const dev = site.environments.find((e) => e.name === DEV_ENVIRONMENT);
  if (dev && dev.release > 0) return <p className="text-sm text-muted-foreground">{EDIT_HERE}</p>;
  return (
    <SectionCard title="No release yet">
      <div className="space-y-3" data-testid="no-release">
        <p className="text-sm text-muted-foreground">{EDIT_HERE} Publish makes the first release from files you already have elsewhere.</p>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" onClick={() => onNavigate(`/sites/${encodeURIComponent(site.name)}/files`)}>
            Edit in Files
          </Button>
          <Button size="sm" variant="outline" onClick={onPublish}>
            Publish
          </Button>
        </div>
      </div>
    </SectionCard>
  );
}

function Guide({ site, canEdit, hidden, onHide }: { site: Site; canEdit: boolean; hidden: boolean; onHide: (h: boolean) => void }) {
  if (branchEnded(site)) return null;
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
    "Publish turns files into a new release and serves it in dev. It's the only way a release is made. Editing files and agents change dev too, and nothing else. dev is where changes are made: only the people who manage this site can open it, unless you share it.",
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

/**
 * MissingEnvironment warns that the application holding a site environment has
 * no environment of its name (#3023), so its endpoints answer Not found. The
 * server sets warning only on an application's part; the reader who may not
 * open applications reads the server's sentence as it is.
 */
export function MissingEnvironment({ env, onNavigate }: { env: SiteEnvironment; onNavigate: (path: string) => void }) {
  if (!env.warning) return null;
  return (
    <Alert variant="warning" data-testid={`env-warning-${env.name}`}>
      <TriangleAlert aria-hidden />
      <AlertDescription>
        {env.application ? (
          <span>
            The application {env.application.name} has no environment named <b>{env.name}</b>, so this environment&apos;s endpoints answer Not found. Add <b>{env.name}</b> to{" "}
            <ApplicationLink name={env.application.name} onNavigate={onNavigate} />, or remove this environment.
          </span>
        ) : (
          env.warning
        )}
      </AlertDescription>
    </Alert>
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
          <p className="text-xs text-muted-foreground">{working ? "Where changes are made and checked before they are promoted" : "Changes by Promote and Roll back"}</p>
          <UsedBy env={env} onNavigate={onNavigate} />
        </div>
        <div className="flex flex-wrap justify-end gap-2">
          <StatusBadge env={env} />
          <EnvironmentBadges env={env} />
        </div>
      </div>
      <MissingEnvironment env={env} onNavigate={onNavigate} />
      <StatusBlock site={site} env={env} canEdit={canEdit} />
      <EnvironmentTile site={site} env={env} />
      <p className="text-sm" data-testid={`env-release-rule-${env.name}`}>
        {releaseRule(env)}
      </p>
      <Release env={env} />
      {canEdit && <FolderLines env={env} />}
      <Addresses site={site} env={env} />
      <WhoCanOpen site={site} env={env} access={access} />
      {canEdit && <KeptLine env={env} />}
      {fixed && (
        <p className="flex items-center gap-1 text-xs text-muted-foreground" data-testid={`fixed-${env.name}`}>
          <Lock className="h-3 w-3" aria-hidden />
          {fixed}
        </p>
      )}
      {canEdit ? <CardActions env={env} movable={movable} onAct={onAct} /> : <ViewerActions env={env} onAct={onAct} />}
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

/** What someone who only opens an environment can do with it. */
function ViewerActions({ env, onAct }: { env: SiteEnvironment; onAct: (d: EnvDialog) => void }) {
  if (env.release === 0) return null;
  return (
    <div className="mt-auto flex border-t pt-3">
      <Button size="sm" variant="outline" onClick={() => onAct({ kind: "capture", env })}>
        Capture
      </Button>
      <Button size="sm" variant="ghost" onClick={() => onAct({ kind: "check", env })}>
        Check addresses
      </Button>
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
      <Button size="sm" variant="outline" disabled={env.release === 0} onClick={() => onAct({ kind: "capture", env })}>
        Capture
      </Button>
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
