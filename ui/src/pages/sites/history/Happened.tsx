import type { ReactNode } from "react";

import type { SiteEvent } from "@/api/sites/history";
import type { Site } from "@/api/sites/site";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import { PageLink, WebLink } from "../parts";
import { sayDelay, toRelease, type Navigate } from "../words";

interface Told {
  event: SiteEvent;
  /** The environments it is about, or "the site". */
  where: ReactNode;
  /** The release it ended with. */
  release: ReactNode;
  subject: ReactNode;
}

type Tell = (t: Told) => ReactNode;

const yes = (detail?: string) => detail === "true";
const Strong = ({ children }: { children: ReactNode }) => <b className="font-semibold">{children}</b>;

function keeps(detail = ""): string {
  if (detail === "default") return "the usual number of releases";
  return Number(detail) > 0 ? `the last ${plural(Number(detail), "release")}` : "all releases";
}

const RELEASES: Record<string, Tell> = {
  publish: ({ release, where }) => <>published {release} to {where}</>,
  promote: ({ release, where }) => <>promoted {release} to {where}</>,
  rollback: ({ event: e, release, where }) => <>rolled {where} back{e.from_release ? ` from release ${sayCount(e.from_release)}` : ""} to {release}</>,
  branch: ({ release, where }) => <>released a branch as {release} to {where}</>,
  application: ({ release, where }) => <>released {release} to {where} for an application</>,
};

const ONLINE: Record<string, Tell> = {
  offline: ({ where }) => <>took {where} offline</>,
  online: ({ where }) => <>brought {where} online again</>,
  redirect: ({ event: e, where }) => <>redirected {where}{e.detail && <> to <WebLink address={e.detail} /></>}</>,
};

const ACCESS: Record<string, Tell> = {
  shared: ({ event: e, where, subject }) => <>shared {where} with {subject}{e.detail === "manage" && ", who can manage it"}</>,
  unshared: ({ subject, where }) => <>took the access to {where} away from {subject}</>,
  owner: ({ subject }) => <>made {subject} the owner</>,
  internal_view: ({ event: e, where }) => (yes(e.detail) ? <>opened {where} to everyone in the organization</> : <>closed {where} to the organization. Only people it is shared with can open it</>),
};

const DOMAINS: Record<string, Tell> = {
  domain_added: ({ subject, where }) => <>added the domain {subject} to {where}</>,
  domain_removed: ({ subject, where }) => <>removed the domain {subject} from {where}</>,
  domain_moved: ({ event: e, subject }) => <>moved the domain {subject} from {e.environments[0]} to {e.environments[1]}</>,
  domain_public: ({ subject }) => <>made {subject} public</>,
  domain_sign_in: ({ subject }) => <>made people sign in at {subject}</>,
  domain_main: ({ subject, where }) => <>made {subject} the main domain of {where}</>,
  domain_mode: ({ event: e, subject }) => (e.detail === "redirect" ? <>made {subject} lead to the main domain</> : <>made {subject} show the website itself</>),
};

const SETTINGS: Record<string, Tell> = {
  rename: ({ event: e, where }) => <>renamed the environment {e.detail} to {where}</>,
  description: () => "changed the description",
  environment_added: ({ where }) => <>added the environment {where}</>,
  environment_removed: ({ where }) => <>removed the environment {where}</>,
  main_address: ({ event: e }) => <>gave the main address of the site to <Strong>{e.detail || "another environment"}</Strong></>,
  folders: ({ where }) => <>changed the folders shown in {where}</>,
  keep_releases: ({ event: e, where }) => <>changed {where} to keep {keeps(e.detail)}</>,
  who_may_release: ({ event: e, where }) => (e.detail === "people" ? <>allowed only people to release to {where}</> : <>allowed assistants to release to {where}</>),
  requires_approval: ({ event: e, where }) => (yes(e.detail) ? <>made releases to {where} need an approval</> : <>removed the approval of releases to {where}</>),
  shared_cache_seconds: ({ event: e, where }) => (Number(e.detail) > 0 ? <>let delivery networks keep copies of {where} for up to {sayDelay(Number(e.detail))}</> : <>stopped delivery networks from keeping copies of {where}</>),
  access: ({ event: e, where }) => (e.detail === "application" ? <>let the application sign people in to {where}</> : <>let the portal sign people in to {where}</>),
  place: ({ event: e, where }) => (e.detail ? <>moved {where} after {e.detail}</> : <>moved {where} to the beginning</>),
};

const TELLS: Record<string, Record<string, Tell>> = { releases: RELEASES, online: ONLINE, access: ACCESS, domains: DOMAINS, settings: SETTINGS };

function subjectOf(e: SiteEvent): ReactNode {
  if (e.subject_kind === "person" && e.subject) return <Strong><PersonName email={e.subject} /></Strong>;
  if (e.subject_kind === "team") return e.subject_name ? <>the team of <Strong>{e.subject_name}</Strong></> : "the team of a project that you cannot open";
  if (e.subject_kind === "persona") return <>the persona <Strong>{e.subject}</Strong></>;
  return <Strong>{e.subject || "somebody"}</Strong>;
}

/** "promoted release 18 to prod", after the name of who did it. */
export function Happened({ event: e, site, onNavigate }: { event: SiteEvent; site: Site; onNavigate: Navigate }) {
  const tell = TELLS[e.kind]?.[e.action];
  if (!tell) return <>changed the site</>;
  const release = e.to_release ? <PageLink to={toRelease(site.name, e.to_release)} onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">release {sayCount(e.to_release)}</PageLink> : "a release";
  return <>{tell({ event: e, where: e.environments.length ? <Strong>{listed(e.environments)}</Strong> : "the site", release, subject: subjectOf(e) })}</>;
}
