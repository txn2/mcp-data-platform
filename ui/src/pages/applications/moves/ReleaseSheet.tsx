import { useState } from "react";
import { ExternalLink } from "lucide-react";

import type { Job } from "@/api/applications/jobs";
import { startRelease, useNextRelease, type NextRelease } from "@/api/applications/moves";
import type { Release } from "@/api/applications/types";
import { Button } from "@/components/ui/button";
import { ChecksField } from "@/components/ui/choice-field";
import type { JobResult } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { useEnvironmentFacts } from "@/api/applications/environments";
import { plural } from "@/lib/values";
import { asksToPromote, lastOf, migrationsAt, type AppPage } from "../page/asks";
import { nameOfChange, siteName } from "../words";
import { refusalIn, useWork } from "../work/work";
import { NotYet, WorkSheet } from "../work/WorkSheet";
import { ChangeList, nextLines, sayMigration } from "./Changes";
import { saySiteRefusal, siteRefusal } from "./siteRefusal";
import { failedMove, stepsOf, useKept, useKeptWhile, usually } from "./MoveWork";

const list = (names: string[]) => (names.length > 3 ? `${names.slice(0, 2).join(", ")} and ${names.length - 2} more` : names.join(", "));

/** "Changed: a, b. New: c. Database: add delivery notes." */
export function noteFrom({ parts, migrations }: Pick<NextRelease, "parts" | "migrations">): string {
  const [changed, fresh] = [(parts ?? []).filter((p) => p.from), (parts ?? []).filter((p) => !p.from)];
  return [
    changed.length ? `Changed: ${list(changed.map(nameOfChange))}.` : "",
    fresh.length ? `New: ${list(fresh.map(nameOfChange))}.` : "",
    migrations?.length ? `Database: ${list(migrations.map((m) => m.name || sayMigration(m)))}.` : "",
  ].filter(Boolean).join(" ");
}

interface Props extends AppPage {
  onClose: () => void;
}

/** Where it goes, and what does not change. */
function sayWhere({ detail }: AppPage, { environment }: NextRelease): string {
  const people = lastOf(detail).name;
  return people === environment ? `It goes to ${environment}, which people use now` : `It goes to ${environment}. ${people} does not change`;
}

/** The migration changes the tables of another environment too, where both use the same ones. */
function SharedTables({ id, next }: { id: string; next: NextRelease }) {
  const shares = useEnvironmentFacts(id).data?.find((e) => e.name === next.environment)?.shares_with ?? [];
  if (shares.length === 0 || !next.migrations?.length) return null;
  const with_ = shares.join(" and ");
  return <Note tone="warn" title={`${next.migrations.length === 1 ? "The migration also changes" : "The migrations also change"} the tables of ${with_}.`}>{next.environment} and {with_} share them.</Note>;
}

function What({ next, detail }: { next: NextRelease } & Pick<AppPage, "detail">) {
  const lines = nextLines(next);
  const coupled = new Set((detail.site_parts ?? []).filter((s) => s.release_mode === "coupled").map((s) => s.part_id));
  return (
    <section aria-label="What changes" className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <p>{lines.length ? <b>{plural(lines.length, "change")}</b> : next.since ? `Nothing has changed since release ${next.since}. ${next.environment} gets the newest version of each part.` : "It has nothing to release yet."}</p>
      <ChangeList label="Changes" lines={lines.map((l) => (coupled.has(l.id.replace(/^site:/, "")) ? { ...l, what: `${l.what}, with each release` } : l))} few={5} />
      {(next.migrations?.length ?? 0) > 0 && <p className="text-xs text-muted-foreground">A rollback reverses a migration only where that is possible, and data in new columns is lost then.</p>}
    </section>
  );
}

function released(page: AppPage, { environment, total }: NextRelease, address: string | undefined): React.ReactNode {
  const now = total ? `${plural(total, "change")} ${total === 1 ? "is" : "are"} now in use there.` : "The newest version of each part is now in use there.";
  const { detail } = page;
  const next = lastOf(detail).name === environment ? "People use it from now on." : `Test it, then ${asksToPromote(page, detail.application.environments[1]!.name) ? "ask to promote" : "promote"} it to ${detail.application.environments[1]!.name}.`;
  return (
    <>
      {now} {next}
      {address && <span className="mt-2 block"><Button asChild variant="link" className="-ml-1 px-1"><a href={address} target="_blank" rel="noreferrer"><ExternalLink aria-hidden />{address.replace(/^https?:\/\//, "")}<span className="sr-only">, opens in a new tab</span></a></Button></span>}
    </>
  );
}

/** The number it got, which is another than expected when somebody released meanwhile. */
const madeBy = (job: Job, next: NextRelease) => (job.answer?.body as Release | undefined)?.number ?? next.number;

function resultOf(job: Job, page: AppPage, next: NextRelease, address: string | undefined): JobResult {
  const { environment } = next;
  if (job.status === "done") {
    return { title: `Release ${madeBy(job, next)} runs in ${environment}`, text: released(page, next, address) };
  }
  const refusal = refusalIn(job);
  const runs = next.since ? `${environment} still runs release ${next.since}.` : "";
  if (siteRefusal(refusal)) return saySiteRefusal(refusal, runs);
  return failedMove(job, { nothing: "Nothing was released, and your note is kept.", runs, todo: "Correct the migration, then release again." });
}

/** What to do with the result. */
function Next({ page, job, next, onForce, onAgain, onClose }: { page: AppPage; job: Job; next: NextRelease; onForce: () => void; onAgain: () => void; onClose: () => void }) {
  const { application } = page.detail;
  const after = application.environments[1];
  const close = <Button type="button" variant="outline" onClick={onClose}>Close</Button>;
  if (job.status === "done") return <>{after && <Button type="button" onClick={() => page.ask({ is: "promote", from: next.environment, release: madeBy(job, next) })}>{asksToPromote(page, after.name) ? "Ask to promote" : "Promote"} to {after.name}…</Button>}{close}</>;
  const refused = siteRefusal(refusalIn(job));
  if (refused) {
    const site = refused.sites[0]?.split("/")[0];
    return <>{site && <Button type="button" onClick={() => page.go(`/sites/${encodeURIComponent(site)}`)}>Open the site</Button>}{refused.mayForce && <Button type="button" variant="outline" onClick={onForce}>Release anyway…</Button>}{close}</>;
  }
  const migrations = refusalIn(job).failure && migrationsAt(page, next.environment);
  return <><Button type="button" onClick={onAgain}>Back to the release</Button>{migrations && <Button type="button" variant="outline" onClick={() => page.go(migrations)}>Open the migrations</Button>}{close}</>;
}

/** Puts the newest versions into use in the first environment (#3375). */
export function ReleaseSheet({ onClose, ...page }: Props) {
  const { data, isError, refetch } = useNextRelease(page.id);
  if (!data) return <NotYet title="Release" what="What the release would change" still="Nothing was released." failed={isError} onRetry={() => void refetch()} onClose={onClose} />;
  return <Asked {...page} newest={data} onClose={onClose} />;
}

interface FormProps {
  page: AppPage;
  next: NextRelease;
  force: boolean;
  sites: string[];
  onSites: (sites: string[]) => void;
  note: string;
  onNote: (note: string) => void;
}

function Form({ page, next, force, sites, onSites, note, onNote }: FormProps) {
  const choices = next.sites_to_choose ?? [];
  const draft = noteFrom(next);
  return (
    <>
      {force && <Note tone="warn" title="A site does not work with this release.">If you release anyway, parts of the site may stop working until someone releases a new version of it. The history shows that you released anyway.</Note>}
      <SharedTables id={page.id} next={next} />
      <What next={next} detail={page.detail} />
      {choices.length > 0 && <ChecksField label="Sites to update at the same time" value={sites} onChange={onSites} options={choices.map((s) => ({ value: s.id, label: siteName(s.id), help: `Version ${s.from} to ${s.to}. Leave it unselected to keep version ${s.from}.` }))} />}
      <div className="grid justify-items-start gap-1">
        <TextAreaField className="w-full" label="Note" rows={4} max={2_000} value={note} onChange={onNote} help="Say what changed for the people who use the application. It is shown in the history." />
        {!note.trim() && draft && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => onNote(draft)}>Write a note from the changes</Button>}
      </div>
    </>
  );
}

function Asked({ onClose, newest, ...page }: Props & { newest: NextRelease }) {
  const [note, setNote, forget] = useKept(`release:${page.id}`);
  const [sites, setSites] = useState<string[]>([]);
  const [force, setForce] = useState(false);
  const work = useWork(
    (job) => (job.status === "done" ? { text: `Release ${(job.answer?.body as Release).number} runs in ${job.environment}` } : { text: `Nothing was released to ${job.environment}`, openLabel: "See why", open: () => page.ask({ is: "release" }) }),
    (job) => { if (job.status === "done") forget(); },
  );
  const next = useKeptWhile(newest, work.job !== undefined);
  const migrations = next.migrations?.length ?? 0;
  const address = useEnvironmentFacts(page.id).data?.find((e) => e.name === next.environment)?.addresses?.[0];
  const again = () => { setForce(true); work.again(); };
  return (
    <WorkSheet
      work={work}
      title={`Release ${next.number}`}
      onClose={onClose}
      running={{
        name: `Releasing ${next.number} to ${next.environment}`,
        steps: stepsOf("release", migrations),
        usual: usually(migrations),
        leave: "You can close this window. The release continues.",
        result: (job) => resultOf(job, page, next, address),
        actions: (job) => <Next page={page} job={job} next={next} onClose={onClose} onAgain={work.again} onForce={again} />,
      }}
      question={{
        about: sayWhere(page, next),
        onSubmit: () => work.start(() => startRelease(page.id, { note: note.trim(), move_sites: sites, ...(force ? { force } : {}) })),
        act: force ? "Release anyway" : "Release",
        doing: "Releasing…",
        refused: "Nothing was released.",
        body: <Form page={page} next={next} force={force} sites={sites} onSites={setSites} note={note} onNote={setNote} />,
      }}
    />
  );
}
