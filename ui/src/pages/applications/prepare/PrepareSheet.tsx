import { useState } from "react";
import { CircleCheck } from "lucide-react";

import type { Job } from "@/api/applications/jobs";
import { savePrepared, usePreparePlan, type PreparedFile, type PreparePlan } from "@/api/applications/environments";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CompareCode } from "@/components/ui/compare";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { SwitchField } from "@/components/ui/choice-field";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";
import { sentence } from "../words";
import { Buttons, refusal } from "../work/buttons";
import { refusalIn, STOPPED, useWork, WorkPanel, type Work, type WorkStep } from "../work/work";

const KIND = { script: "Automation", library: "Library", migration: "Migration" } as const;
const STEPS: WorkStep[] = [{ id: "checking", name: "Reading the application" }, { id: "testing", name: "Testing the changes", unit: "file" }, { id: "saving", name: "Saving the new versions", unit: "file" }];

/** What trying the new text with recorded runs showed. */
function sayTried({ kind, replayed, differences }: PreparedFile): string {
  if (kind === "migration") return "A migration is not tested here. It runs for the first time with the next release.";
  const runs = replayed?.length ?? 0;
  if (runs === 0) return kind === "library" ? "It is tested with the automations that use it." : "There are no recorded runs to compare with. The tests of this automation passed.";
  return (differences?.length ?? 0) === 0 ? `Tested with ${plural(runs, "recorded run")}. The results are the same.` : `Tested with ${plural(runs, "recorded run")}. ${plural(differences!.length, "result")} ${differences!.length === 1 ? "is" : "are"} different.`;
}

function File({ file }: { file: PreparedFile }) {
  const [open, setOpen] = useState(false);
  const { kind, name, names, version, before, after, refusal: refused } = file;
  const differences = file.differences ?? [];
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-1 py-2.5">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1"><b className="min-w-0 wrap-anywhere">{name}</b>{refused && <Badge variant="destructive">Refused</Badge>}</div>
      <p className="text-xs text-muted-foreground">{KIND[kind]}. {names === 0 ? "It loads the new version of a library." : `The name appears in it ${names === 1 ? "once" : `${names} times`}.`} {kind === "migration" ? "Not applied yet" : `Version ${version} to ${version + 1}`}</p>
      {refused ? <p className="text-destructive">{sentence(refused)}</p> : <p>{sayTried(file)}</p>}
      {differences.length > 0 && <ul className="list-disc pl-4.5 text-warn">{differences.map((d) => <li key={d} className="wrap-anywhere">{d}</li>)}</ul>}
      <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the changes" : "Show the changes"}</Button>
      {open && <CompareCode title={name} before={before} after={after} />}
    </li>
  );
}

/** Texts with the name in them. Nobody but a person knows whether they mean the schema. */
function Values({ plan }: { plan: PreparePlan }) {
  const values = plan.values ?? [];
  if (values.length === 0) return null;
  return (
    <Note tone="warn" title={`Check ${plural(values.length, "text")} yourself.`}>
      {values.length === 1 ? "It contains" : "They contain"} “{plan.schema}” inside a value, so {values.length === 1 ? "it is" : "they are"} not changed. If a text is there to find the tables, write current_schema() instead of the name.
      <ul className="mt-1.5 grid gap-1">{values.map((v) => <li key={`${v.kind}${v.name}${v.line}`} className="wrap-anywhere"><b>{v.name}</b>, line {v.line}: <code className="font-mono text-code">{v.text}</code></li>)}</ul>
    </Note>
  );
}

function Plan({ plan }: { plan: PreparePlan }) {
  const files = plan.files ?? [];
  const refused = files.filter((f) => f.refusal).length;
  return (
    <>
      <p>These files contain the name of the schema “{plan.schema}”. The name is removed, so that each environment uses its own tables. Lines that give rights to its database roles are removed. Automations that use a changed library load its new version.</p>
      {refused > 0 && <Note tone="error" title={refused === 1 ? "One file cannot be saved." : `${refused} files cannot be saved.`}>The other files are not saved either, until {refused === 1 ? "it is" : "they are"} corrected.</Note>}
      <Values plan={plan} />
      <ul aria-label="Files that change" className="divide-y">{files.map((f) => <File key={`${f.kind}:${f.id}`} file={f} />)}</ul>
    </>
  );
}

/** What is left to do once the new versions are saved. */
function Saved({ files, environment, onClose, ask }: Pick<AppPage, "ask"> & { files: number; environment: string; onClose: () => void }) {
  return (
    <Sheet open title="Next steps" onClose={onClose} dirty={false} footer={<><Button type="button" variant="outline" onClick={onClose}>Later</Button><Button type="button" onClick={() => ask({ is: "release" })}>Release…</Button></>}>
      <p className="flex items-start gap-2"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />{plural(files, "new version is", "new versions are")} saved. They do not run yet.</p>
      <ol className="grid list-decimal gap-2 pl-5">
        <li><b>Make a release.</b> The new versions run in {environment} after it.</li>
        <li><b>Add the environment.</b> It gets its own empty tables.</li>
      </ol>
    </Sheet>
  );
}

const Later = ({ onClose }: { onClose: () => void }) => <Button type="button" variant="outline" onClick={onClose}>Close</Button>;

const titleOf = (name: string) => `Prepare “${name}” for more environments`;

/** Reading and trying the changes can take minutes, and nothing is saved by it. */
function Reading({ name, error, onRetry, onClose }: { name: string; error: Error | null; onRetry: () => void; onClose: () => void }) {
  return (
    <Sheet open title={titleOf(name)} about="Nothing is changed yet" onClose={onClose} dirty={false} footer={<Later onClose={onClose} />}>
      {error ? <NotLoaded small what="The changes" still="Nothing was changed." details={error.message} onRetry={onRetry} /> : <Loading usual="This can take a few minutes." label="Reading the application">Checking the automations and migrations, and testing the changes with recorded runs. This can take a few minutes.<LoadingRows rows={4} /></Loading>}
    </Sheet>
  );
}

function NoChanges({ name, ask, onClose }: { name: string; ask: AppPage["ask"]; onClose: () => void }) {
  return (
    <Sheet open title={titleOf(name)} onClose={onClose} dirty={false} footer={<><Later onClose={onClose} /><Button type="button" onClick={() => ask({ is: "add-environment" })}>Add environment…</Button></>}>
      <Say small icon={CircleCheck} title="No changes are needed">No automation or migration names a schema. You can add an environment now.</Say>
    </Sheet>
  );
}

const countOf = (list: unknown[] | null | undefined) => list?.length ?? 0;

const failedOf = (job: Job) => ({ title: "The changes were not saved", text: job.status === "stopped" ? STOPPED : sentence(refusalIn(job).detail ?? "The server did not give a reason."), still: "The application runs as before." });

/** Why it cannot be saved yet. */
function whyNot({ files, values }: PreparePlan, checked: boolean): string | undefined {
  if (files?.some((f) => f.refusal)) return "Fix the files that cannot be saved first.";
  if (!files?.length) return "There is nothing to save. Change the texts in the automations.";
  return values?.length && !checked ? "Confirm that you checked the texts." : undefined;
}

function Review({ id, name, plan, work, onRead, onClose }: { id: string; name: string; plan: PreparePlan; work: Work; onRead: () => void; onClose: () => void }) {
  const [checked, setChecked] = useState(false);
  const count = plural(countOf(plan.files), "file");
  const values = countOf(plan.values);
  const old = work.refused?.type?.endsWith(":changed-since");
  return (
    <Sheet
      open
      wide
      title={titleOf(name)}
      about={`${count} will be changed`}
      startAt="title"
      onClose={onClose}
      dirty={false}
      busy={work.starting}
      onSubmit={() => work.start(() => savePrepared(id, plan.version))}
      failure={refusal("Nothing was saved.", old ? { message: "The files were changed since you opened this window." } : work.refused, <Button type="button" variant="link" size="text" onClick={onRead}>Read the changes again</Button>)}
      footer={<Buttons onClose={onClose} act={`Save changes to ${count}`} busy={work.starting} reason={old ? "Read the changes again first." : whyNot(plan, checked)} />}
    >
      <Plan plan={plan} />
      {values > 0 && <SwitchField label={`I checked ${values === 1 ? "the text" : "the texts"} above`} value={checked} onChange={setChecked} />}
    </Sheet>
  );
}

/** Takes the schema's name out of the code, so that the same code runs in a second environment (#3371). */
export function PrepareSheet({ detail, id, ask, onClose }: AppPage & { onClose: () => void }) {
  const { name, environments } = detail.application;
  const work = useWork((job) => (job.status === "done" ? { text: `${name} is ready for a second environment. Release it next.` } : { text: `The changes to ${name} were not saved`, openLabel: "See why", open: () => ask({ is: "prepare" }) }));
  const { job } = work;
  const { data: plan, error, refetch } = usePreparePlan(id, !job);
  const files = countOf(plan?.files);
  if (job?.status === "done") return <Saved files={files} environment={environments[0]!.name} ask={ask} onClose={onClose} />;
  if (job) {
    return (
      <Sheet open title={titleOf(name)} onClose={() => { work.leave(); onClose(); }} dirty={false}>
        <WorkPanel work={work} name="Saving the changes" steps={STEPS} usual="This can take a few minutes." leave="You can close this window. The work continues." result={failedOf} actions={<><Button type="button" onClick={work.again}>Read the changes again</Button><Later onClose={onClose} /></>} />
      </Sheet>
    );
  }
  if (!plan) return <Reading name={name} error={error} onRetry={() => void refetch()} onClose={onClose} />;
  if (files + countOf(plan.values) === 0) return <NoChanges name={name} ask={ask} onClose={onClose} />;
  return <Review id={id} name={name} plan={plan} work={work} onRead={() => { work.again(); void refetch(); }} onClose={onClose} />;
}
