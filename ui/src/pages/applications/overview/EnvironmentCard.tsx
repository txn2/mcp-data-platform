import { useState } from "react";
import { Copy } from "lucide-react";

import type { EnvironmentFacts } from "@/api/applications/environments";
import { hostOf, type SignInService } from "@/api/applications/signIn";
import type { Environment, EnvironmentSchema, NamedMigration } from "@/api/applications/types";
import { useName } from "@/api/portal/hooks/names";
import { ActionMenu } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button, IconButton } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Note } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { Fact, Facts, ItemLink, When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { asksToPromote, firstOf, lastOf, migrationsAt, sitesIn, waitingOf, type AppPage } from "../page/asks";
import { byAssistant } from "../words";
import { menuOf } from "./environmentMenu";

interface Props extends AppPage {
  environment: Environment;
  /** Missing when it could not be read. */
  facts?: EnvironmentFacts;
  service?: SignInService;
  signedIn: number;
}

/** "Since 2 days ago, by Priya Shah" */
function Moved({ facts, first }: { facts: EnvironmentFacts; first: boolean }) {
  const by = useName(facts.moved?.by) ?? facts.moved?.by;
  if (!facts.moved) return <p className="text-xs text-muted-foreground">{first ? "New releases go here first." : `Promote a release from ${facts.before} to start.`}</p>;
  const { action, at, by_agent } = facts.moved;
  return <p className="text-xs text-muted-foreground">{action === "release" ? "Released" : "Since"} <When at={at} className={IN_LINE} />, by {by}{by_agent && `. ${byAssistant({ by_agent, decided_by: "" })}`}</p>;
}

/** Its release, and how that stands beside the environment before it. */
function Tags({ release, facts: { behind, before, same, waiting, approved, failed } }: { release: number; facts: EnvironmentFacts }) {
  const beside = release > 0 && before;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <b>{release ? `Release ${release}` : "No release yet"}</b>
      {beside && behind > 0 && <Badge variant="secondary">{plural(behind, "release")} behind {before}</Badge>}
      {beside && same && <Badge variant="secondary">Same as {before}</Badge>}
      {failed && <Badge variant="destructive">Migration failed</Badge>}
      {waiting && <Badge variant="outline">Waiting for approval</Badge>}
      {approved && <Badge variant="outline">Approved</Badge>}
    </div>
  );
}

function Failed({ environment: { name, release }, failed: { version, name: migration }, page }: { environment: Environment; failed: NamedMigration; page: AppPage }) {
  const error = migrationsAt(page, name);
  return (
    <Note tone="error" title={`Migration ${version}${migration ? `, “${migration}”,` : ""} failed.`}>
      {release ? `${name} still runs release ${release}` : `${name} still has no release`}, and nothing else changed there.{page.mayEdit && " Correct the migration, make a new release and promote that one."}
      {error && <>{" "}<Button type="button" variant="link" size="text" onClick={() => page.go(error)}>Show the error</Button></>}
    </Note>
  );
}

/** What waits or failed there. */
function Standing({ environment, facts, ...page }: Props) {
  const { release } = environment;
  if (!facts) return <b>{release ? `Release ${release}` : "No release yet"}</b>;
  const { before, waiting, failed } = facts;
  return (
    <>
      <Tags release={release} facts={facts} />
      <Moved facts={facts} first={!before} />
      {waiting && <Note title={waiting.question}>{asksToPromote(page, environment.name) ? "It waits until an administrator approves it." : "It waits until a person allows it."} <Button type="button" variant="link" size="text" onClick={() => page.go(`/approvals/${encodeURIComponent(waiting.id)}`)}>Open the request</Button></Note>}
      {failed && <Failed environment={environment} failed={failed} page={page} />}
    </>
  );
}

function Address({ environment: { name }, facts, detail, ask }: Props) {
  const [address] = facts?.addresses ?? [];
  const endpoints = detail.endpoints?.[name]?.length ?? 0;
  return (
    <Fact label="Address">
      {address ? <span className="flex items-center gap-1"><a href={address} target="_blank" rel="noreferrer" className="min-w-0 rounded-sm text-link wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{hostOf(address)}</a><IconButton label={`Copy the address of ${name}`} variant="ghost" onClick={() => copyText(address, "The address")}><Copy aria-hidden /></IconButton></span> : <span className="text-muted-foreground">{facts ? "No web address of its own" : "Not loaded"}</span>}
      {endpoints > 0 && <div><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => ask({ is: "endpoints", environment: name })}>{plural(endpoints, "endpoint")}</Button></div>}
    </Fact>
  );
}

/** How far its tables are: "2 migrations waiting". */
function sayTables({ problem, pending, migration_version }: EnvironmentSchema): string {
  if (problem) return "Not available";
  if (pending?.length) return `${plural(pending.length, "migration")} waiting`;
  return migration_version ? "Up to date" : "Empty";
}

const isCurrent = ({ problem, pending }: EnvironmentSchema) => !problem && !pending?.length;

/** The tables of another environment are changed too, until it gets its own. */
function Shares({ name, shares, mayMove, ask }: { name: string; shares: string[]; mayMove: boolean; ask: AppPage["ask"] }) {
  if (shares.length === 0) return null;
  return <div>It shares its tables with {shares.join(" and ")}. {mayMove && <Button type="button" variant="link" size="text" onClick={() => ask({ is: "own-tables", environment: name })}>Create separate tables…</Button>}</div>;
}

function DatabaseFact({ environment: { name }, facts, detail, admin, ask }: Props) {
  const of = detail.schema?.environments?.find((e) => e.environment === name);
  if (!of) return <Fact label="Database"><span className="text-muted-foreground">None</span></Fact>;
  return (
    <Fact label="Database">
      <div className={isCurrent(of) ? "" : "text-warn"}>{sayTables(of)}</div>
      {of.problem && <div className="text-xs text-muted-foreground">{of.problem}</div>}
      <div className="text-xs text-muted-foreground">Schema {of.schema}</div>
      <Shares name={name} shares={facts?.shares_with ?? []} mayMove={admin && name !== lastOf(detail).name} ask={ask} />
    </Fact>
  );
}

const FEW = 3;
const some = (names: string[]) => (names.length > FEW ? `${names.slice(0, FEW).join(", ")} and ${names.length - FEW} more` : names.join(", "));

function Sites({ detail, environment, go }: Props) {
  return sitesIn(detail, environment.name).map(({ part_id }) => {
    const name = part_id.split("/")[0]!;
    const to = `/sites/${encodeURIComponent(name)}`;
    return <div key={part_id}><ItemLink name={name} href={inBase(to)} onOpen={() => go(to)} /></div>;
  });
}

const RULES = {
  who: { people: "People only", anyone: "People and assistants" },
  runs: (only: boolean) => (only ? "Released versions only" : "Released versions, and automations without a release"),
};

function FactsOf(props: Props) {
  const { environment: e, facts, detail, service, mayEdit, ask } = props;
  const connections = facts?.connections ?? [];
  const automations = (detail.script_parts ?? []).filter((s) => s.pinned[e.name]).length;
  const sites = sitesIn(detail, e.name).length;
  return (
    <Facts>
      <Address {...props} />
      {connections.length > 0 && <Fact label="Connections">{some(connections)}</Fact>}
      <Fact label="Automations">{automations ? <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => ask({ is: "automations", environment: e.name })}>{plural(automations, "automation")}</Button> : <span className="text-muted-foreground">None</span>}</Fact>
      {sites > 0 && <Fact label="Sites"><Sites {...props} /></Fact>}
      {detail.schema && <DatabaseFact {...props} />}
      {mayEdit && <Fact label="Sign-in">{service ? hostOf(service.issuer) : "With a portal account"}</Fact>}
      <Fact label="Releases by">{RULES.who[e.who_may_release]}</Fact>
      <Fact label="Runs">{RULES.runs(e.released_only)}</Fact>
    </Facts>
  );
}

/** The release that goes there next. An approval is for one release, also when a newer one came meanwhile. */
const nextOf = ({ approved, promote }: EnvironmentFacts) => approved?.release ?? promote;

/** Promoting is the next step. After a failed migration that is to correct it, not to promote the same release again. */
const isNext = (detail: AppPage["detail"], { failed }: EnvironmentFacts) => waitingOf(detail) === 0 && firstOf(detail).release > 0 && !failed;

const promoteVerb = (asks: boolean, { approved }: EnvironmentFacts) => (asks && !approved ? "Ask to promote" : "Promote");

/** The way on from the environment before this one. The owner asks for it, until an administrator approved it. */
function Promote({ environment: { name }, facts, ...page }: Props) {
  const asks = asksToPromote(page, name);
  const from = facts?.before;
  if (!facts || !from || !nextOf(facts) || !(page.admin || asks)) return null;
  return <Button type="button" variant={isNext(page.detail, facts) ? "default" : "outline"} wrap className="justify-self-start max-md:w-full" reason={facts.waiting ? "This promotion is waiting for approval." : undefined} onClick={() => page.ask({ is: "promote", from })}>{promoteVerb(asks, facts)} release {nextOf(facts)} to {name}…</Button>;
}

/** One place the application runs in: its release, and how it is set up. */
export function EnvironmentCard(props: Props) {
  const { environment, service, signedIn } = props;
  const narrow = useIsMobile();
  const [open, setOpen] = useState(false);
  const shown = !narrow || open;
  return (
    <Card asChild className="gap-3">
      <section aria-label={environment.name}>
        <CardContent className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
          <div className="flex items-center justify-between gap-2">
            <h3 className="min-w-0 text-base font-semibold wrap-anywhere">{environment.name}</h3>
            <ActionMenu label={`More actions for ${environment.name}`} {...menuOf(props, environment, service !== undefined, signedIn, props.facts)} />
          </div>
          <Standing {...props} />
          <Promote {...props} />
          {shown && <FactsOf {...props} />}
          {narrow && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide details" : "Show details"}</Button>}
        </CardContent>
      </section>
    </Card>
  );
}
