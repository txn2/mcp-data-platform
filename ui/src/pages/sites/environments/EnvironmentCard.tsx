import { useState, type ReactNode } from "react";
import { ArrowRight, Ban, CircleDashed, Hourglass, ImageOff, LoaderCircle, Upload } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeEnvironment } from "@/api/sites/environments";
import { useSiteFolders } from "@/api/sites/folders";
import { makesRelease, useJobResults, useRunningJobs, useSiteJob, type SiteJob } from "@/api/sites/jobs";
import { DEV, environmentBefore, isReadOnly, mayChange, pictureOf, statusOf, useSiteRequests, type EnvironmentFacts, type Site, type SiteEnvironment } from "@/api/sites/site";
import { AuthImg } from "@/components/AuthImg";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { Badge } from "@/components/ui/badge";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { useSiteDialog } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { CopyButton, PageLink, WebLink } from "../parts";
import { useSendings } from "../publish/sending";
import { hasNews } from "../publish/useFollow";
import { bareAddress, toSite, wordsOf, type Navigate } from "../words";
import { EnvironmentMenu } from "./EnvironmentMenu";
import { useAnotherPicture } from "./anotherPicture";
import { openTo } from "./openTo";
import { phaseWords, SAY_OFFLINE, sayBack } from "./words";

interface CardProps {
  site: Site;
  environment: SiteEnvironment;
  /** Missing until they are read. */
  facts?: EnvironmentFacts;
  /** How many people the whole organization is. */
  internal?: number;
  /** The picture stands beside the text, where the cards are one below the other. */
  flat: boolean;
  onNavigate: Navigate;
}

/** One environment: what is online in it, for whom, and the next thing to do (#3381). */
export function EnvironmentCard(props: CardProps) {
  const { site, environment: e, facts, flat } = props;
  const heading = `environment-${e.name}`;
  return (
    <Card asChild className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2.5 px-3.5 py-3", flat && "grid-cols-[15rem_minmax(0,1fr)] gap-x-4")}>
      <li aria-labelledby={heading}>
        <div className="col-span-full flex items-center justify-between gap-2">
          <h3 id={heading} className="min-w-0 text-base font-semibold wrap-anywhere">{e.name}</h3>
          <EnvironmentMenu site={site} environment={e} />
        </div>
        <Picture site={site} environment={e} />
        <div className="grid min-w-0 content-start gap-2.5">
          <Release {...props} />
          <States {...props} />
          <Next {...props} facts={facts} />
          <Details {...props} />
        </div>
      </li>
    </Card>
  );
}

const NO_PICTURE = {
  offline: [Ban, "Offline"], redirect: [ArrowRight, "Redirects"], empty: [CircleDashed, "No release yet"], wait: [Hourglass, "Creating preview"], none: [ImageOff, "No preview available"],
} as const;

function pictureState(e: SiteEnvironment, failed: boolean): keyof typeof NO_PICTURE | "" {
  const status = statusOf(e);
  if (status !== "online") return status;
  if (!e.release) return "empty";
  if (!failed) return "";
  return e.tile_failure && !e.tile_asked ? "none" : "wait";
}

function Picture({ site, environment: e }: Pick<CardProps, "site" | "environment">) {
  const [failed, setFailed] = useState("");
  const again = useAnotherPicture(site, e);
  const src = pictureOf(site.name, e.name, e.release, e.tile_drawn_at);
  const state = pictureState(e, failed === src);
  const box = "h-36 w-full rounded-md border bg-muted";
  if (state) {
    const [Sign, words] = NO_PICTURE[state];
    return <div className={cn(box, "grid place-content-center justify-items-center gap-1.5 border-dashed text-muted-foreground max-md:h-20")}><Sign aria-hidden className="size-5.5" /><span>{words}</span>{state === "none" && again && <Button type="button" variant="link" className="px-1" busy={again.busy && "Working…"} onClick={again.ask}>Create preview</Button>}</div>;
  }
  const lost = () => setFailed(src);
  return <AuthImg src={src} alt={`Preview of the home page in ${e.name}`} className={cn(box, "object-cover object-top")} onLoadFailed={lost} onError={lost} />;
}

/** What it says of one environment that waits for an approval. */
const useWaiting = (site: Site, name: string) =>
  (useSiteRequests(site.name, site.permissions.manage).data?.items ?? []).some((r) => r.kind === "promote" && r.status !== "denied" && r.environment === name);

const NoteOf = ({ text }: { text?: string }) => <p className={cn("line-clamp-2 wrap-anywhere", !text && "text-muted-foreground")}>{text || "No note"}</p>;

function sayEmpty(site: Site, name: string): string {
  if (isReadOnly(site)) return `This branch had no release in ${name}.`;
  const before = environmentBefore(site, name);
  return before ? `Promote a release from ${before.name}.` : "New releases are published here first.";
}

function Release({ site, environment: e, facts }: CardProps) {
  if (!e.release) return <div className="grid gap-0.5"><b className="font-semibold">No release yet</b><p className="text-muted-foreground">{sayEmpty(site, e.name)}</p></div>;
  return (
    <div className="grid gap-1">
      <p className="flex flex-wrap items-center gap-2"><b className="font-semibold">Release {sayCount(e.release)}</b><Behind site={site} environment={e} facts={facts} /></p>
      {facts?.release && <NoteOf text={facts.release.note?.trim()} />}
      {facts?.changed_at && <p className="text-muted-foreground">{e.name === DEV ? "Published" : "Since"} <When at={facts.changed_at} />, by <PersonName email={facts.changed_by} /></p>}
    </div>
  );
}

function Behind({ site, environment: e, facts }: Pick<CardProps, "site" | "environment" | "facts">) {
  const waiting = useWaiting(site, e.name);
  const before = environmentBefore(site, e.name);
  if (!before || waiting || statusOf(e) !== "online") return null;
  if (facts?.behind?.releases) return <Badge variant="secondary">{plural(facts.behind.releases, "release")} behind {facts.behind.of}</Badge>;
  return before.release === e.release ? <Badge variant="secondary">Same as {before.name}</Badge> : null;
}

/** What is out of the ordinary, each with the way out of it. */
function States({ site, environment: e, onNavigate }: CardProps) {
  const status = statusOf(e);
  return (
    <>
      {status === "offline" && (
        <Note tone="error" title="Message shown to visitors:">
          <p className="wrap-anywhere whitespace-pre-line">{e.message || SAY_OFFLINE}</p>
          {e.back_at && <p className="text-muted-foreground">Expected back: {sayBack(new Date(e.back_at))}</p>}
          <Since words="Offline since" environment={e} />
          <BringOnline site={site} environment={e} />
        </Note>
      )}
      {status === "redirect" && (
        <Note tone="warn" title="Visitors are redirected to another website">
          <p><WebLink address={e.redirect_to ?? ""} />{e.keep_path && "(same page)"}.</p>
          <Since words="Since" environment={e} />
          <BringOnline site={site} environment={e} />
        </Note>
      )}
      {e.warning && <Note tone="warn"><p>{e.warning}</p>{e.application && <PageLink to={`/applications/${encodeURIComponent(e.application.name)}`} onNavigate={onNavigate}>Open application</PageLink>}</Note>}
      <Unmade site={site} environment={e} onNavigate={onNavigate} />
    </>
  );
}

const Since = ({ words, environment: e }: { words: string; environment: SiteEnvironment }) =>
  e.status_changed_at ? <p className="text-muted-foreground">{words} <When at={e.status_changed_at} />, by <PersonName email={e.status_changed_by} /></p> : null;

function BringOnline({ site, environment: e }: Pick<CardProps, "site" | "environment">) {
  const change = useChangeEnvironment(site.name);
  const done = useSiteDone(site.name);
  if (!mayChange(site)) return null;
  const say = e.release ? `${e.name} is online with release ${sayCount(e.release)}` : `${e.name} is online. It has no release yet.`;
  return (
    <div className="mt-1.5 grid justify-items-start gap-1">
      <Button type="button" variant="outline" busy={change.isPending && "Working…"} onClick={() => change.mutate({ name: e.name, status: "online" }, { onSuccess: (a) => done(say, a.undo) })}>Bring online</Button>
      {change.isError && <p role="alert">{e.name} could not be brought online: {wordsOf(change.error)}</p>}
    </div>
  );
}

/** Pages that could not be made from a folder of the site. */
function Unmade({ site, environment: e, onNavigate }: Pick<CardProps, "site" | "environment" | "onNavigate">) {
  const has = (e.folders ?? []).some((f) => f.content);
  const { data } = useSiteFolders(site.name, site.permissions.manage && has);
  const failures = data?.pages.find((p) => p.environment === e.name)?.failures.length ?? 0;
  if (failures === 0) return null;
  return <Note tone="error" title={`${plural(failures, "page")} could not be created from the content folder.`}>Visitors see the last version that worked. <PageLink to={toSite(site.name, "/media")} onNavigate={onNavigate}>Open Content</PageLink></Note>;
}

/** The one thing to do next: publish in the first one, promote in the others. */
function Next(props: CardProps) {
  if (!mayChange(props.site)) return null;
  return props.environment.name === DEV ? <PublishNext {...props} /> : <PromoteNext {...props} />;
}

function PublishNext({ site, environment: e }: CardProps) {
  const ask = useSiteDialog();
  const sending = useSendings((s) => s.sendings[site.name]);
  const running = useRunningJobs(site.name, true).data?.jobs.find(makesRelease);
  if (sending?.state === "sending") return <Working title="Sending files" about={`${sayCount(sending.sent)} of ${sayCount(sending.total)}`} onShow={() => ask({ kind: "publish" })} />;
  if (running) return <Running site={site.name} job={running} />;
  return (
    <>
      <Ended site={site.name} />
      <Button type="button" variant={e.release ? "outline" : "default"} className="justify-self-start max-md:w-full" onClick={() => ask({ kind: "publish" })}><Upload aria-hidden />Publish files…</Button>
    </>
  );
}

const isLast = (site: Site, e: SiteEnvironment) => site.environments[site.environments.length - 1] === e;

const Different = ({ files, from }: { files: number; from: string }) => files > 0 && <p className="text-muted-foreground">{plural(files, "file")} {files === 1 ? "is" : "are"} different in {from}.</p>;

function PromoteNext({ site, environment: e, facts }: CardProps) {
  const ask = useSiteDialog();
  const waiting = useWaiting(site, e.name);
  const before = environmentBefore(site, e.name);
  if (!before || before.release <= e.release || waiting) return null;
  const strong = isLast(site, e) || site.environments.length < 3;
  return (
    <div className="grid justify-items-start gap-1">
      <Button type="button" wrap variant={strong ? "default" : "outline"} className="max-md:w-full" onClick={() => ask({ kind: "promote", environment: e.name })}>Promote release {sayCount(before.release)} to {e.name}…</Button>
      {e.release > 0 && <Different files={facts?.behind?.files ?? 0} from={before.name} />}
    </div>
  );
}

const dialogOf = (job: Pick<SiteJob, "kind">) => (job.kind === "crawl" ? "copy" : "publish");

function Running({ site, job }: { site: string; job: SiteJob }) {
  const ask = useSiteDialog();
  // The card shows the new release as soon as it is there.
  const now = useSiteJob(site, job.id).data ?? job;
  return <Working title={job.kind === "crawl" ? "Copying website" : "Publishing a new release"} about={job.kind === "crawl" && now.step === 1 ? `${plural(now.pages, "page")} so far` : phaseWords(now)[now.step - 1]} onShow={() => ask({ kind: dialogOf(job), job: job.id })} />;
}

function Working({ title, about, onShow }: { title: string; about?: string; onShow: () => void }) {
  return (
    <div role="status" className="grid justify-items-start gap-0.5 rounded-md border bg-muted px-3 py-2">
      <span className="flex items-center gap-2 font-semibold"><LoaderCircle aria-hidden className="size-4 animate-spin motion-reduce:animate-none" />{title}</span>
      {about && <span className="text-muted-foreground">{about}</span>}
      <Button type="button" variant="link" className="-ml-1 px-1" onClick={onShow}>Show progress</Button>
    </div>
  );
}

/** A result nobody has looked at yet. */
function Ended({ site }: { site: string }) {
  const ask = useSiteDialog();
  const job = useJobResults(site, true).data?.items.find((j) => makesRelease(j) && hasNews(j));
  if (!job) return null;
  const copy = job.kind === "crawl";
  const good = job.status === "done";
  const words = good ? `${bareAddress(job.source)} was copied.` : job.status === "stopped" ? "Publishing was stopped." : copy ? "The website was not copied." : "Nothing was published.";
  return <Note tone={good ? "plain" : "error"} title={words}><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => ask({ kind: dialogOf(job), job: job.id })}>{good ? "Show result" : "Show details"}</Button></Note>;
}

/** Where it is, who can open it, and who may put a release in it. */
function Details({ site, environment: e, facts, internal }: CardProps) {
  const phone = useIsMobile();
  const [open, setOpen] = useState(false);
  const ask = useSiteDialog();
  const address = site.addresses[e.name] ?? "";
  return (
    <>
      {phone && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide details" : "Show details"}</Button>}
      {(!phone || open) && (
        <dl className="grid border-t">
          <Row label="Address">{address ? <span className="flex min-w-0 items-center gap-1">{e.release ? <WebLink address={address} cut /> : <span className="min-w-0 text-muted-foreground wrap-anywhere">{bareAddress(address)}</span>}<CopyButton text={address} what="The address" label={`Copy address of ${e.name}`} /></span> : <span className="text-muted-foreground">None</span>}</Row>
          <Row label="Visible to"><OpenTo environment={e} facts={facts} internal={internal} />{mayChange(site) && <Button type="button" variant="link" className="px-1" aria-label={`Share ${e.name}`} onClick={() => ask({ kind: "share", environment: e.name })}>Share…</Button>}</Row>
          <Row label="Releases by">{e.who_may_release === "people" ? "People only" : "People and assistants"}</Row>
        </dl>
      )}
    </>
  );
}

const Row = ({ label, children }: { label: string; children: ReactNode }) => <div className="grid grid-cols-[5.5rem_minmax(0,1fr)] items-center gap-2 border-b py-1 last:border-b-0"><dt className="text-muted-foreground">{label}</dt><dd className="flex min-w-0 flex-wrap items-center gap-x-1.5 md:min-h-6.5">{children}</dd></div>;

function OpenTo({ environment, facts, internal }: { environment: SiteEnvironment; facts?: EnvironmentFacts; internal?: number }) {
  const { icon: Sign, words } = openTo(environment, facts, internal);
  return <span className="inline-flex min-w-0 items-start gap-1.25"><Sign aria-hidden className="mt-0.75 size-3.5 shrink-0" /><span className="min-w-0 wrap-anywhere">{words}</span></span>;
}

