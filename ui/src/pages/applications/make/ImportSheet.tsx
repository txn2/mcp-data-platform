import { useState } from "react";

import { readBundle, startImport, FILE_MOST, type Bundle, type Imported, type ImportRefusal, type NameGroup } from "@/api/applications/bundle";
import { findApplications } from "@/api/applications/list";
import type { Job } from "@/api/applications/jobs";
import { Button } from "@/components/ui/button";
import type { JobResult } from "@/components/ui/job";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { UploadField } from "@/components/ui/upload-field";
import type { Picked } from "@/lib/upload";
import { formatBytes } from "@/lib/format";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { useQuery } from "@tanstack/react-query";
import { pageOf, sentence, type Navigate } from "../words";
import { Buttons, refusal } from "../work/buttons";
import { DatabaseSaid, refusalIn, STOPPED, useWork, WorkPanel, type WorkStep } from "../work/work";
import { FormsToApprove, FormsWaiting } from "./WaitingForms";
import { chosenFor, GROUPS, namesOf, useNamesHere, type NamesHere } from "./importNames";

/** "a, b and c" */
const andOf = (all: string[]) => (all.length < 2 ? all.join("") : `${all.slice(0, -1).join(", ")} and ${all[all.length - 1]}`);

/** Whether an application with this name is here, which gets new versions then. */
function useIsHere(name: string | undefined) {
  return useQuery({
    queryKey: ["applications", "is-here", name],
    queryFn: () => findApplications(name!).then((found) => found.items.some((a) => a.name === name)),
    enabled: name !== undefined,
  }).data;
}

/** What the file holds: "It contains 7 automations and 9 migrations." */
function sayContent({ scripts, schema }: Bundle): string {
  const [automations, migrations] = [scripts?.length ?? 0, schema?.migrations?.length ?? 0];
  return `The file contains ${andOf([plural(automations, "automation"), ...(migrations ? [plural(migrations, "migration")] : [])])}.`;
}

interface NamesProps {
  bundle: Bundle;
  here: NamesHere;
  chosen: Record<string, string>;
  onChoose: (name: string, value: string | null) => void;
}

function Content({ known, ...names }: NamesProps & { known: boolean }) {
  return (
    <>
      {known && <Note title="An application with this name exists here.">The import adds new versions of its parts and makes a new release.</Note>}
      <p>{sayContent(names.bundle)}</p>
      <FormsToApprove bundle={names.bundle} known={known} />
      <Names {...names} />
    </>
  );
}

function Names({ bundle, here, chosen, onChoose }: NamesProps) {
  const groups = namesOf(bundle);
  const count = groups.reduce((n, g) => n + g.names.length, 0);
  if (count === 0) return null;
  return (
    <>
      <p>This application uses {plural(count, "name")} from the other portal. {count === 1 ? "Select the matching item" : "For each name, select the matching item"} in this portal.</p>
      {groups.map(({ group, names }) => (
        <section key={group} aria-label={GROUPS[group].title} className="grid grid-cols-[minmax(0,1fr)] gap-3">
          <h3 className="text-sm font-semibold">{GROUPS[group].title}</h3>
          {names.map((name) => <NameField key={name} group={group} name={name} here={here} value={chosenFor(group, name, chosen, here)} onChoose={onChoose} />)}
        </section>
      ))}
    </>
  );
}

function NameField({ group, name, here, value, onChoose }: { group: NameGroup; name: string; here: NamesHere; value: string | null; onChoose: (name: string, value: string | null) => void }) {
  const { one } = GROUPS[group];
  const { names, source } = here[group];
  const same = names.includes(name);
  return (
    <PickOneField
      label={name}
      required
      source={source}
      missing={`Select a ${one}.`}
      help={source.loading || source.failed || same ? undefined : `No ${one} here has this name. Select one to use instead.`}
      value={value}
      onChange={(next) => onChoose(name, next)}
    />
  );
}

const stepsFor = (bundle: Bundle, known: boolean): WorkStep[] => [
  { id: "checking", name: "Checking the file and its names" },
  { id: "creating", name: known ? "Finding the application" : "Creating the application" },
  { id: "parts", name: "Creating the automations", unit: "automation", total: bundle.scripts?.length },
  ...(bundle.schema?.migrations?.length ? [{ id: "migrations" as const, name: "Applying the migrations", unit: "migration", total: bundle.schema.migrations.length }] : []),
  { id: "releasing", name: known ? "Making the new release" : "Making the first release" },
];

/** "7 automations: 5 new, 1 with a new version, 1 unchanged" */
function sayScripts(scripts: NonNullable<Imported["scripts"]>): string {
  const all = Object.values(scripts);
  const said = ([["created", "new"], ["new_version", "with a new version"], ["unchanged", "unchanged"]] as const).map(([is, word]) => [all.filter((s) => s === is).length, word] as const).filter(([n]) => n > 0);
  return `${plural(all.length, "automation")}: ${said.map(([n, word]) => `${n} ${word}`).join(", ")}`;
}

const NEWS = { created: "new", new_version: "with a new version", unchanged: "unchanged" };

const sayOff = (n: number) => `${plural(n, "schedule is", "schedules are")} off. Check the application, then turn ${n === 1 ? "it" : "each one"} on in its automation.`;
const sayLeftOut = (names: string[]) => `Not in the file: ${names.join(", ")}. Publish ${names.length === 1 ? "it" : "them"} in this portal.`;

function sayApplied(release: Imported["release"]) {
  const applied = release?.changes?.applied?.length;
  return applied && `${plural(applied, "migration was", "migrations were")} applied`;
}

/** What came of an import, a line for each fact. */
function madeLines({ scripts, release, schedules_off: off, left_out }: Imported): string[] {
  return [
    Object.keys(scripts ?? {}).length && sayScripts(scripts!),
    sayApplied(release),
    release && `Release ${release.number}`,
    off && sayOff(off),
    left_out?.length && sayLeftOut(left_out.map((l) => l.name)),
  ].filter((line): line is string => Boolean(line));
}

function Made({ made, onNavigate }: { made: Imported; onNavigate: Navigate }) {
  const names = Object.entries(made.scripts ?? {}).sort(([a], [b]) => compareNames(a, b));
  return (
    <>
      <ul className="grid list-disc gap-1 pl-4.5">{madeLines(made).map((line) => <li key={line} className="wrap-anywhere">{line}</li>)}</ul>
      <FormsWaiting forms={made.forms_waiting ?? []} onNavigate={onNavigate} />
      {names.length > 0 && (
        <details className="mt-2">
          <summary className="cursor-pointer font-medium max-md:min-h-11 max-md:content-center">Names of the automations</summary>
          <ul className="mt-1 grid gap-1">{names.map(([name, is]) => <li key={name} className="wrap-anywhere">{name} <span className="text-muted-foreground">{NEWS[is]}</span></li>)}</ul>
        </details>
      )}
    </>
  );
}

/** What an import that stopped left here. */
const Stopped = ({ made, onNavigate }: { made: Imported; onNavigate: Navigate }) => (
  <>
    <p className="mb-1">These parts are in this portal now.{made.release ? "" : " The application has no new release."}</p>
    <Made made={made} onNavigate={onNavigate} />
  </>
);

function resultOf(job: Job, name: string, onNavigate: Navigate): JobResult {
  if (job.status === "stopped") return { title: "The import stopped", text: STOPPED };
  if (job.status === "done") return { title: `“${name}” is imported`, text: <Made made={job.answer?.body as Imported} onNavigate={onNavigate} /> };
  const { imported, failure, detail }: ImportRefusal = refusalIn(job);
  if (!imported) return { title: "Nothing was imported", text: sentence(detail ?? "The server did not give a reason.") };
  return {
    title: failure ? "A migration failed during the import" : "The import stopped",
    text: failure ? <DatabaseSaid failure={failure} /> : sentence(detail ?? "The server did not give a reason."),
    todo: `${failure ? "Correct the migration in the other portal, make a release there, and export it again. " : ""}Parts that were already created are not created twice when you import again.`,
    still: <Stopped made={imported} onNavigate={onNavigate} />,
  };
}

/** Reads the chosen file. */
function useFile() {
  const [picked, setPicked] = useState<Picked | null>(null);
  const [read, setRead] = useState<Bundle | string | null>(null);
  const choose = (file: Picked | null) => {
    setPicked(file);
    setRead(null);
    if (!file?.file || file.size > FILE_MOST) return;
    void file.file.text().then((text) => setRead(readBundle(text, file.name)));
  };
  return { picked, choose, bundle: typeof read === "object" ? read : null, wrong: typeof read === "string" ? read : undefined };
}

function After({ failed, onAgain, onOpen, onClose }: { failed: boolean; onAgain: () => void; onOpen: () => void; onClose: () => void }) {
  return (
    <>
      <Button type="button" onClick={failed ? onAgain : onOpen}>{failed ? "Back" : "Open the application"}</Button>
      <Button type="button" variant="outline" onClick={onClose}>Close</Button>
    </>
  );
}

const HowToExport = () => (
  <ol className="grid list-decimal gap-1 pl-5">
    <li>In the other portal, open the application and select Export.</li>
    <li>Select the exported file here.</li>
  </ol>
);

const titleOf = (bundle: Bundle | null) => (bundle ? `Import “${bundle.application.name}”` : "Import an application");
const sayFile = (bundle: Bundle | null, picked: Picked | null) => (bundle ? [bundle.release && `Release ${bundle.release}`, picked && formatBytes(picked.size)].filter(Boolean).join(", ") : "From another portal");

/** Every name of the file with the one it stands for here. */
const mappedOf = (bundle: Bundle, chosen: Record<string, string>, here: NamesHere) =>
  Object.fromEntries(namesOf(bundle).flatMap(({ group, names }) => names.map((n) => [n, chosenFor(group, n, chosen, here) ?? ""])));

/** "2 names of 4 still need a match" */
function sayLeft(bundle: Bundle | null, chosen: Record<string, string>, here: NamesHere): string | undefined {
  const matches = bundle ? Object.values(mappedOf(bundle, chosen, here)) : [];
  const left = matches.filter((m) => m === "").length;
  return left ? `${plural(left, "name")} of ${matches.length} still ${left === 1 ? "needs" : "need"} a match` : undefined;
}

/** Brings in an application from another portal (#3368). */
export function ImportSheet({ onClose, onNavigate }: { onClose: () => void; onNavigate: Navigate }) {
  const { picked, choose, bundle, wrong } = useFile();
  const [chosen, setChosen] = useState<Record<string, string>>({});
  const here = useNamesHere();
  const name = bundle?.application.name ?? "";
  const known = useIsHere(bundle?.application.name) === true;
  const work = useWork((job) => (job.status === "done" ? { text: `“${job.application}” is imported`, openLabel: "Open the application", open: () => onNavigate(pageOf(job.application)) } : { text: `The import of “${job.application}” stopped` }));
  const { job } = work;
  const close = () => { work.leave(); onClose(); };
  const title = titleOf(bundle);

  if (job && bundle) {
    return (
      <Sheet open title={title} onClose={close} dirty={false}>
        <WorkPanel
          work={work}
          name={`Importing “${name}”`}
          steps={stepsFor(bundle, known)}
          leave="You can close this window. The import continues, and the application appears in the list."
          result={(j) => resultOf(j, name, onNavigate)}
          actions={<After failed={job.status === "failed"} onAgain={work.again} onOpen={() => onNavigate(pageOf(name))} onClose={onClose} />}
        />
      </Sheet>
    );
  }
  const onChoose = (n: string, v: string | null) => setChosen(({ [n]: _old, ...rest }) => (v === null ? rest : { ...rest, [n]: v }));
  return (
    <Sheet
      open
      title={title}
      about={sayFile(bundle, picked)}
      onClose={close}
      dirty={picked !== null}
      busy={work.starting}
      onSubmit={() => bundle && work.start(() => startImport(bundle, mappedOf(bundle, chosen, here)))}
      failure={refusal("Nothing was imported.", work.refused)}
      footer={<Buttons onClose={close} act={known ? "Import new release" : "Import application"} busy={work.starting} doing="Importing…" reason={bundle ? undefined : "Select a file first."} left={sayLeft(bundle, chosen, here)} />}
    >
      {!bundle && <HowToExport />}
      <UploadField label="Exported file" required value={picked} onChange={choose} error={wrong} rules={{ maxSize: FILE_MOST, endings: ["json"] }} help="The file does not contain sites. Publish them in this portal after the import." />
      {bundle && <Content bundle={bundle} known={known} here={here} chosen={chosen} onChoose={onChoose} />}
    </Sheet>
  );
}
