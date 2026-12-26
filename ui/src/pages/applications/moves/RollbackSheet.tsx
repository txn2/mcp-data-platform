import { useState } from "react";

import type { Job } from "@/api/applications/jobs";
import { startRollback, useMovePreview, useNewestReleases, type Move } from "@/api/applications/moves";
import type { NamedMigration, Release } from "@/api/applications/types";
import { newerVersion, type NewerVersion } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import type { JobResult } from "@/components/ui/job";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { useNames } from "@/api/portal/hooks/names";
import type { JobEnd } from "@/lib/jobFollow";
import { listed } from "@/lib/peopleWords";
import { plural, sayWhen } from "@/lib/values";
import { lastOf, type AppPage } from "../page/asks";
import { refusalIn, useWork, type Work } from "../work/work";
import { WorkSheet } from "../work/WorkSheet";
import { sentence } from "../words";
import { ChangeList, migrationLines, moveLines } from "./Changes";
import { appliedBy, failedMove, siteWasLeft, stepsOf, useKeptWhile, useMadeBy, usually } from "./MoveWork";

const OFFERED = 4;
const READ = 30;

interface Props extends AppPage {
  environment: string;
  /** The release it was asked for, from the history. */
  to?: number;
  onClose: () => void;
}

const othersIn = (migrations?: Move["migrations"]) => migrations?.others ?? [];
const missingIn = (migrations?: Move["migrations"]) => migrations?.missing ?? [];
const sayVersion = (m: NamedMigration) => `${m.version}, “${m.name}”`;
/** "Migration 9, “add shelves”" */
const sayVersions = (all: NamedMigration[]) => `${all.length === 1 ? "Migration" : "Migrations"} ${listed(all.map(sayVersion))}`;

/** Migrations that no release brought are in the way: nothing can be reversed below them. */
function InTheWay({ others, environment }: { others: NamedMigration[]; environment: string }) {
  const one = others.length === 1;
  return <Note tone="warn" title={`${environment} cannot be rolled back now.`}>{sayVersions(others)} {one ? "was" : "were"} applied to {environment}, but by none of the releases that would be taken back. Reverse {one ? "it" : "them"} first, or make a release that includes {one ? "it" : "them"}.</Note>;
}

/** The release needs tables that are not there any more, and a rollback adds none. */
function NotThere({ missing, environment, release }: { missing: NamedMigration[]; environment: string; release: number }) {
  const one = missing.length === 1;
  return <Note tone="warn" title={`${environment} cannot go to release ${release} now.`}>It needs {one ? "migration" : "migrations"} {listed(missing.map(sayVersion))}, which {one ? "is" : "are"} not applied to {environment}, and a rollback applies none. Choose an older release, or promote or make a release that has {one ? "it" : "them"}.</Note>;
}

/** Why the tables stay as they are, or what is lost when they do not. */
function Tables({ move: { migrations, environment } }: { move: Move }) {
  const revert = migrations.revert ?? [];
  if (revert.length > 0) {
    return <Note tone="warn" title={`${plural(revert.length, "migration is", "migrations are")} reversed.`}>Data in the columns and tables {revert.length === 1 ? "it" : "they"} added is deleted permanently.</Note>;
  }
  if (migrations.shared_with?.length) return <p>No migration is reversed, because {environment} shares its tables with {migrations.shared_with.join(" and ")}.</p>;
  return <p>No migration is reversed{migrations.kept ? `: ${migrations.kept.replace(/\.$/, "")}` : ""}. The tables and their data stay as they are.</p>;
}

/** What going back changes, and what it leaves alone. */
function WhatChanges({ move, people }: { move: Move; people: boolean }) {
  const { environment, recorded_as, release } = move;
  return (
    <section aria-label="What changes" className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p><b>Rolling back changes {environment} only.</b> {people ? "People get it at once." : "Everyone who tests there gets it at once."}{recorded_as ? ` It is recorded as release ${recorded_as}, with the content of release ${release}.` : ""}</p>
      <ChangeList label={`What changes in ${environment}`} lines={[...migrationLines(move.migrations.revert, "will be reversed"), ...moveLines(move)]} />
      <Tables move={move} />
      <p className="text-xs text-muted-foreground">Sites that are updated separately keep their version.</p>
    </section>
  );
}

const sayOption = (r: Release, name: string | undefined) => `${r.note ? `${r.note.length > 100 ? `${r.note.slice(0, 99)}…` : r.note}. ` : ""}${sayWhen(new Date(r.created_at))}, by ${name ?? r.created_by}`;

/** The release whose content runs: after a rollback the one it went back to. */
function contentOf(all: Release[], running: number): number {
  const restored = all.find((r) => r.number === running)?.restored;
  return restored && restored < running ? contentOf(all, restored) : running;
}

/** The newest releases before what runs, and the one the history was asked for. */
function useEarlier(id: string, running: number, to: number | undefined) {
  const read = useNewestReleases(id, READ);
  const newest = read.data?.items ?? [];
  const all = newest.filter((r) => r.number < running);
  const content = contentOf(newest, running);
  const some = all.filter((r) => r.number < content).slice(0, OFFERED);
  const asked = all.find((r) => r.number === to);
  return { ...read, offered: asked && !some.includes(asked) ? [asked, ...some] : some };
}

interface ChoiceProps {
  earlier: ReturnType<typeof useEarlier>;
  target?: number;
  onChoose: (release: number) => void;
}

/** Which release to go back to. */
function Choice({ earlier: { offered, data, isError, refetch }, target, onChoose }: ChoiceProps) {
  const names = useNames(offered.map((r) => r.created_by));
  if (!data) return isError ? <NotLoaded small what="The earlier releases" onRetry={() => void refetch()} /> : <Loading />;
  if (offered.length === 0) return <p>There is no earlier release.</p>;
  return (
    <RadioField
      label="Go back to"
      help={data.all > OFFERED + 1 ? "These are the newest. For an older release, use its menu in the tab Releases." : undefined}
      value={String(target)}
      onChange={(v) => onChoose(Number(v))}
      options={offered.map((r) => ({ value: String(r.number), label: `Release ${r.number}`, help: sayOption(r, names[r.created_by.toLowerCase()]) }))}
    />
  );
}

function Effect({ move, failed, onRetry, people }: { move?: Move; failed: boolean; onRetry: () => void; people: boolean }) {
  const others = othersIn(move?.migrations);
  if (others.length > 0) return <InTheWay others={others} environment={move!.environment} />;
  const missing = missingIn(move?.migrations);
  if (missing.length > 0) return <NotThere missing={missing} environment={move!.environment} release={move!.release} />;
  if (move) return <WhatChanges move={move} people={people} />;
  return failed ? <NotLoaded small what="What this would change" still="Nothing was rolled back." onRetry={onRetry} /> : <Loading />;
}

/** The release an environment runs, 0 for none. */
const runningIn = ({ application }: AppPage["detail"], environment: string) => application.environments.find((e) => e.name === environment)?.release ?? 0;
const reversedBy = (move: Move | undefined) => move?.migrations.revert?.length ?? 0;

/** What was reversed before it stopped, and stays so. */
function sayReversed(job: Job, move: Move | undefined): string {
  const done = appliedBy(job, move?.migrations.revert);
  return done.length ? `${sayVersions(done)} ${done.length === 1 ? "is" : "are"} reversed already.` : "";
}

function resultOf(job: Job, environment: string, runs: string, move?: Move): JobResult {
  const reversed = reversedBy(move);
  if (siteWasLeft(job)) return { title: `${environment} is back to release ${move?.release}, but a site was not updated`, text: sentence(refusalIn(job).detail ?? ""), todo: "Open the site and roll it back there." };
  if (job.status !== "done") return failedMove(job, { nothing: "Nothing was rolled back.", runs, stays: sayReversed(job, move), todo: "Correct the part of the migration that reverses it, or go back to a release that needs no reversing." });
  const data = reversed ? `${plural(reversed, "migration was", "migrations were")} reversed.` : "The tables and their data are as they were.";
  return { title: `${environment} is back to release ${move?.release}`, text: `${move?.recorded_as ? `It is recorded as release ${move.recorded_as}. ` : ""}${data}` };
}

/** The environment runs another release than the one the question was about. */
function Newer({ newer, environment }: { newer: NewerVersion; environment: string }) {
  const made = useMadeBy(newer);
  return <Note tone="warn" title={`${environment} runs release ${newer.latest_version} now. Nothing was rolled back.`}>It ran release {newer.version} when you were asked.{made} Read below what going back changes, and decide again.</Note>;
}

/** Said when the window was closed before it ended. */
function sayEnd(job: Job, environment: string, open: () => void): JobEnd {
  if (job.status === "done") return { text: `${environment} is back to an earlier release` };
  if (siteWasLeft(job)) return { text: `${environment} was rolled back, but a site was not updated` };
  const newer = newerVersion(job.answer);
  return { text: newer ? `${environment} was not rolled back: it runs release ${newer.latest_version} now` : `${environment} was not rolled back`, openLabel: newer ? "Look again" : "See why", open };
}

/** What was chosen stays, unless it is no earlier release than the one that runs by now. */
const targetOf = (chosen: number | undefined, running: number, newer: NewerVersion | null, offered: Release[]) =>
  chosen !== undefined && (!newer || chosen < running) ? chosen : offered[0]?.number;

/** The work, and the other release that stopped it. After that the question is asked again. */
function useRollbackWork({ environment, ask }: Props, chosen: number | undefined) {
  const [after, setAfter] = useState("");
  const work = useWork((job) => sayEnd(job, environment, () => ask({ is: "rollback", environment, to: chosen })), (job) => setAfter(job.id));
  const newer = newerVersion(work.job?.answer);
  const shown: Work = newer ? { ...work, job: undefined } : work;
  return { work: shown, newer, after, going: shown.job !== undefined, stale: newer !== null && work.job?.id !== after };
}

/** Which release it goes back to, and what that changes. */
function useRollback(props: Props) {
  const { id, detail, environment, to } = props;
  const [chosen, choose] = useState<number | undefined>(to);
  const { work, newer, after, going, stale } = useRollbackWork(props, chosen);
  const running = useKeptWhile(newer?.latest_version ?? runningIn(detail, environment), going);
  const earlier = useEarlier(id, running, to);
  const target = targetOf(chosen, running, newer, earlier.offered);
  const preview = useMovePreview(id, environment, "rollback", { release: target, after, on: target !== undefined && !going });
  const move = useKeptWhile(preview.data, going);
  return { work, newer, running, earlier, target, choose, move: stale ? undefined : move, failed: preview.isError, retry: () => void preview.refetch() };
}

function whyNot(move: Move | undefined): string | undefined {
  if (!move) return "What it changes is not known yet.";
  if (othersIn(move.migrations).length > 0) return "Migrations that belong to no release would be reversed.";
  return missingIn(move.migrations).length > 0 ? `Release ${move.release} needs migrations that are not applied.` : undefined;
}

/** After a refusal of the moment the same is tried again; after another one, another release may do. */
const goOn = (job: Job) => (job.answer?.status === 409 ? "Try again" : "Choose another release");

/** Puts an environment back to an earlier release (#3370, #3375). */
export function RollbackSheet(props: Props) {
  const { environment, onClose, id, detail } = props;
  const { work, newer, running, earlier, target, choose, move, failed, retry } = useRollback(props);
  const reversed = reversedBy(move);
  const start = (shown: Move) => {
    choose(shown.release);
    work.start(() => startRollback(id, environment, shown));
  };
  return (
    <WorkSheet
      work={work}
      title={`Roll back ${environment}`}
      onClose={onClose}
      running={{
        name: `Rolling ${environment} back to release ${target}`,
        steps: stepsOf("rollback", reversed),
        usual: usually(reversed),
        leave: "You can close this window. The rollback continues, and a message appears when it is ready.",
        result: (job) => resultOf(job, environment, `${environment} still runs release ${running}.`, move),
        actions: (job) => <><Button type="button" onClick={onClose}>Close</Button>{job.status === "failed" && !siteWasLeft(job) && <Button type="button" variant="outline" onClick={work.again}>{goOn(job)}</Button>}</>,
      }}
      question={{
        about: `It runs release ${running} now`,
        onSubmit: () => move && start(move),
        act: `Roll back to release ${target ?? ""}`.trim(),
        doing: "Rolling back…",
        reason: whyNot(move),
        destructive: reversed > 0,
        refused: "Nothing was rolled back.",
        body: (
          <>
            {newer && <Newer newer={newer} environment={environment} />}
            <Choice earlier={earlier} target={target} onChoose={choose} />
            {target !== undefined && <Effect move={move} failed={failed} onRetry={retry} people={lastOf(detail).name === environment} />}
          </>
        ),
      }}
    />
  );
}
