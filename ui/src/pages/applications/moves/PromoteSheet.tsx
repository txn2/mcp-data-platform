import { useState } from "react";

import { useEnvironmentFacts } from "@/api/applications/environments";
import type { Job } from "@/api/applications/jobs";
import { startPromotion, useMovePreview, type Move } from "@/api/applications/moves";
import type { NamedMigration } from "@/api/applications/types";
import { newerVersion, type NewerVersion } from "@/api/changes";
import { Button } from "@/components/ui/button";
import type { JobResult } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import type { JobEnd } from "@/lib/jobFollow";
import { plural } from "@/lib/values";
import { asksToPromote, migrationsAt, type AppPage } from "../page/asks";
import { refusalIn, useWork, type Work } from "../work/work";
import { NotYet, WorkSheet } from "../work/WorkSheet";
import { sentence } from "../words";
import { AskToPromote } from "./AskToPromote";
import { appliedBy, failedMove, sayApplied, siteWasLeft, stepsOf, useKeptWhile, useMadeBy, usually } from "./MoveWork";
import { PromotionChanges } from "./PromotionChanges";

interface Props extends AppPage {
  /** The environment whose release goes on to the next one. */
  from: string;
  /** The release that is meant. Without it, the owner's approved one comes first. */
  release?: number;
  onClose: () => void;
}

function After({ job, move, page, onAgain, onClose }: { job: Job; move: Move; page: AppPage; onAgain: () => void; onClose: () => void }) {
  const done = job.status === "done";
  const failed = job.status === "failed" && refusalIn(job).failure !== undefined;
  const migrations = failed && migrationsAt(page, move.environment);
  return (
    <>
      {migrations && <Button type="button" onClick={() => page.go(migrations)}>Open the migrations</Button>}
      {job.status === "failed" && !failed && <Button type="button" onClick={onAgain}>Try again</Button>}
      <Button type="button" variant={done ? "default" : "outline"} onClick={onClose}>Close</Button>
      {done && page.admin && move.running > 0 && <Button type="button" variant="outline" onClick={() => page.ask({ is: "rollback", environment: move.environment, to: move.running })}>Roll back to release {move.running}…</Button>}
    </>
  );
}

function resultOf(job: Job, { environment: to, release, migrations }: Move, runs: string): JobResult {
  const applied = migrations.apply?.length ?? 0;
  if (job.status === "done") return { title: `${to} runs release ${release}`, text: `${applied ? `${plural(applied, "migration was", "migrations were")} applied.` : "The new versions are in use now."} No data was copied.` };
  if (siteWasLeft(job)) return { title: `${to} runs release ${release}, but a site was not updated`, text: sentence(refusalIn(job).detail ?? ""), todo: "Try again. It updates the sites that are left." };
  return failedMove(job, { nothing: "Nothing was promoted.", runs, stays: sayApplied(appliedBy(job, migrations.apply), to), todo: "Correct the migration, make a new release, and promote that one." });
}

/** The environment got another release than the one the question was about. */
function Newer({ newer, from, to, applied, runs }: { newer: NewerVersion; from: string; to: string; applied: NamedMigration[]; runs: string }) {
  const { version, latest_version: latest } = newer;
  const made = useMadeBy(newer);
  return applied.length > 0
    ? <Note tone="warn" title={`${from} got release ${latest} while the migrations of release ${version} were applied.`}>{sayApplied(applied, to)} Nothing else changed. {runs}{made} Review the changes below, then try again.</Note>
    : <Note tone="warn" title={`${from} has release ${latest} now. Nothing was promoted.`}>This window was about release {version}.{made} Review the changes below, then try again.</Note>;
}

/** Said when the window was closed before it ended. */
function sayEnd(job: Job, from: string, to: string, move: Move | undefined, open: () => void): JobEnd {
  if (job.status === "done") return { text: `The promotion to ${to} is done` };
  if (siteWasLeft(job)) return { text: `${to} was promoted, but a site was not updated`, openLabel: "Promote again…", open };
  const newer = newerVersion(job.answer);
  if (!newer) return { text: `Nothing was promoted to ${to}`, openLabel: "See why", open };
  const applied = appliedBy(job, move?.migrations.apply);
  return { text: `Release ${newer.version} was not promoted: ${from} has release ${newer.latest_version} now.${applied.length ? ` ${sayApplied(applied, to)}` : ""}`, openLabel: `See release ${newer.latest_version}`, open };
}

/** What the question is about, the work, and the newer release that stopped it. */
function usePromotion({ id, detail, ask, from, approved }: Props & Approved) {
  const list = detail.application.environments;
  const to = list[list.findIndex((e) => e.name === from) + 1]?.name ?? "";
  const [ended, setEnded] = useState<{ id: string; applied: NamedMigration[] }>({ id: "", applied: [] });
  const { data, isError, refetch } = useMovePreview(id, from, "promote", { release: approved, after: ended.id, on: to !== "" });
  const work: Work = useWork((job) => sayEnd(job, from, to, move, () => ask({ is: "promote", from, release: approved })), (job) => setEnded({ id: job.id, applied: appliedBy(job, move?.migrations.apply) }));
  const newer = newerVersion(work.job?.answer);
  const move: Move | undefined = useKeptWhile(data, work.job !== undefined && !newer);
  // After a newer release the question is asked again, once it is read what that one changes.
  const read = newer === null || work.job?.id === ended.id;
  return { to, move: read ? move : undefined, newer, applied: ended.applied, work: newer ? { ...work, job: undefined } : work, failed: isError, retry: () => void refetch() };
}

/** Moves the release of one environment to the next one (#3370). The owner asks for it first (#3753). */
export function PromoteSheet(props: Props) {
  const { data } = useEnvironmentFacts(props.id);
  const [next] = useState(() => data?.find((e) => e.before === props.from));
  if (!next || !asksToPromote(props, next.name)) return <Promotion {...props} />;
  const approved = next.approved?.release;
  return approved && approved === (props.release ?? approved) ? <Promotion {...props} approved={approved} /> : <AskToPromote {...props} />;
}

/** The release an administrator approved for the owner. `from` can run a newer one. */
interface Approved { approved?: number }

function Promotion(props: Props & Approved) {
  const { from, onClose, ...page } = props;
  const { to, move, newer, applied, work, failed, retry } = usePromotion(props);
  if (!move) return <NotYet title={`Promote to ${to}`} what={`What would change in ${to}`} still="Nothing was promoted." failed={failed} onRetry={retry} onClose={onClose} />;
  const count = move.migrations.apply?.length ?? 0;
  const runs = move.running ? `${to} still runs release ${move.running}.` : `${to} has no release yet.`;
  return (
    <WorkSheet
      work={work}
      title={`Promote release ${move.release} to ${to}?`}
      onClose={onClose}
      running={{
        name: `Promoting release ${move.release} to ${to}`,
        steps: stepsOf("promote", count),
        usual: usually(count),
        leave: "You can close this window. The promotion continues, and a message appears when it is ready.",
        result: (job) => resultOf(job, move, runs),
        actions: (job) => <After job={job} move={move} page={page} onAgain={work.again} onClose={onClose} />,
      }}
      question={{
        about: move.running ? `${to} runs release ${move.running} now` : `${to} has no release yet`,
        onSubmit: () => work.start(() => startPromotion(page.id, from, move.release)),
        act: `Promote to ${to}`,
        doing: "Promoting…",
        refused: "Nothing was promoted.",
        still: runs,
        body: <>{newer && <Newer newer={newer} from={from} to={to} applied={applied} runs={runs} />}<PromotionChanges move={move} /></>,
      }}
    />
  );
}
