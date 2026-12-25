import { useState, type ReactNode } from "react";

import { differencesOf, refusalsOf, type Difference } from "@/api/automations/code";
import { takeLibrary, useLibraryChanges, type LibraryChanges, type UsedLibrary } from "@/api/automations/libraries";
import { useAutomationsChanged } from "@/api/automations/list";
import { useWork } from "@/api/automations/one";
import { restoreVersion } from "@/api/automations/versions";
import { toastWithUndo, type NewerVersion } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { listed } from "@/lib/scheduleWords";
import { sayCount } from "@/lib/values";
import { SUMMARY_MAX } from "../code/AskSave";
import { Differences } from "../code/Differences";
import { hasDraft } from "../code/draft";
import { Refusals } from "../code/Refusals";
import type { One } from "../page/useOne";
import { SavedSince, sayNewer } from "../parts/SavedSince";
import { useReadVersion } from "../parts/useReadVersion";
import { quoted, titleOf, whyNot } from "../words";
import { WhatIsNew } from "./WhatIsNew";

interface Props {
  one: One;
  library: UsedLibrary;
  nameOf: (email: string) => string;
  onClose: () => void;
}

const it = (one: One) => (one.row.library ? "This library" : "This automation");
const names = (list: LibraryChanges["functions"]) => listed(list.map((f) => f.name));

/** With whose access the new version runs. */
function sayWho({ row, nameOf }: One): string {
  if (row.library) return "Automations keep the version of this library that they use.";
  const owner = row.owner && nameOf(row.owner);
  return `It runs with this version from now on, with your access${owner && owner !== "You" ? `, not with the access of ${owner}` : ""}.`;
}

function sayChanged(used: LibraryChanges["functions"], library: UsedLibrary, one: One): string {
  const changed = used.filter((f) => f.change === "changed");
  if (changed.length === 0) return `${listed(library.functions)} ${library.functions.length === 1 ? "is" : "are"} the same as before.`;
  return `${names(changed)} ${changed.length === 1 ? "works" : "work"} differently. ${it(one)} uses ${changed.length === 1 ? "it" : "them"}.`;
}

/** What the newer version means for this automation, before anything is tried. */
function Effects({ one, library, nameOf, to, changes }: Omit<Props, "onClose"> & { to: number; changes: LibraryChanges }) {
  const used = changes.functions.filter((f) => f.used);
  const gone = used.filter((f) => f.change === "gone");
  const news = (library.newer ?? []).filter((v) => v.version <= to);
  if (!changes.fits) {
    return (
      <>
        <Note tone="warn" title={`Version ${sayCount(to)} no longer has ${names(gone) || "a function that is used here"}.`}>{it(one)} uses {gone.length > 1 ? "them" : "it"}, so the code has to be changed first.</Note>
        <WhatIsNew versions={news} nameOf={nameOf} />
      </>
    );
  }
  return (
    <>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5"><h3 className="font-semibold">What is new since version {sayCount(library.version)}</h3><WhatIsNew versions={news} nameOf={nameOf} most={4} /></div>
      <ul className="list-disc pl-5 wrap-anywhere">
        <li>{sayChanged(used, library, one)}</li>
        <li>Only line {sayCount(library.line)} of the code changes. It becomes version {sayCount(one.full.contract.version + 1)} of {one.row.library ? "this library" : "this automation"}.</li>
        <li>The tests run first. If one fails, nothing is changed.{!one.row.library && " If the result is different, you see how before anything is saved."}</li>
        <li>{sayWho(one)}</li>
      </ul>
    </>
  );
}

function Different({ differences, to, was, said, onSay }: { differences: Difference[]; to: number; was: number; said: string; onSay: (text: string) => void }) {
  return (
    <>
      <p>With version {sayCount(to)} of the library, the last runs give another result than with version {sayCount(was)}:</p>
      <Differences list={differences} />
      <TextAreaField label="What will it do differently?" required missing="Write what changes." help="People see this text under “What changed”." max={SUMMARY_MAX} rows={3} value={said} onChange={onSay} />
    </>
  );
}

function sayRefused(error: unknown, to: number, library: UsedLibrary): ReactNode {
  if (!error || differencesOf(error)) return null;
  const refusals = refusalsOf(error);
  if (refusals.length === 0) return <Note tone="error" title="Nothing was changed">{whyNot(error)}</Note>;
  return (
    <Note tone="error" title={`Nothing was changed. With version ${sayCount(to)}: ${refusals[0]!.title}`}>
      <Refusals refusals={refusals} />
      <p>Change the code in Source, or stay with version {sayCount(library.version)}.</p>
    </Note>
  );
}

function useTake({ one, library, onClose }: Props, to: number) {
  const { id, full } = one;
  const read = useReadVersion(id, full.contract.version);
  const { version } = read;
  const after = useAutomationsChanged();
  const work = useWork();
  const [said, setSaid] = useState(`It uses version ${to} of “${library.display_name || library.name}”.`);
  const differences = differencesOf(work.error);
  const send = () => {
    if (differences && !said.trim()) return;
    work.mutate(async () => {
      const made = await takeLibrary(id, version, { name: library.name, version: to, change_summary: said.trim(), ...(differences && { user_agreed: true }) }).catch(async (err: unknown) => {
        if (!(await read.caughtSave(err))) throw err;
      });
      if (!made) return;
      onClose();
      toastWithUndo(`Version ${sayCount(made.version)} uses version ${sayCount(to)} of the library`, () => restoreVersion(id, version, made.version, { change_summary: `It uses version ${library.version} of the library again.`, user_agreed: true }), after);
    });
  };
  // The differences are asked for once: while they are sent again, they stay in sight.
  const [asked, setAsked] = useState<Difference[]>();
  if (differences && differences !== asked) setAsked(differences);
  return { work, said, setSaid, send, differences: asked, newer: read.newer };
}

/** Which version, where there are several, and what it means. */
function Choose({ props, to, onTo, changes }: { props: Props; to: number; onTo: (to: number) => void; changes: ReturnType<typeof useLibraryChanges> }) {
  const newer = props.library.newer ?? [];
  const items = newer.map((v, i) => ({ id: String(v.version), name: `Version ${v.version}${i === 0 ? ", the newest" : ""}`, detail: v.change_summary }));
  return (
    <>
      {newer.length > 1 && <PickOneField label="Version" required source={{ word: ["version", "versions"], placeholder: "Search", items }} value={String(to)} onChange={(v) => { if (v) onTo(Number(v)); }} />}
      {changes.isPending && <LoadingRows rows={3} />}
      {changes.isError && <NotLoaded small what="What is different" still="Nothing was changed." onRetry={() => void changes.refetch()} />}
      {changes.data && <Effects {...props} to={to} changes={changes.data} />}
    </>
  );
}

function sayTitle(differs: boolean, several: boolean, button: string): string {
  if (differs) return "This changes what the automation does";
  return several ? "Use a newer version?" : `${button}?`;
}

const Since = ({ id, newer }: { id: string; newer: NewerVersion | null }) => newer && <SavedSince id={id} newer={newer} />;
const sayFailure = (error: unknown, to: number, library: UsedLibrary, newer: NewerVersion | null) => sayRefused(error, to, library) || (newer && sayNewer(newer));

function UseSheet(props: Props) {
  const { one, library, onClose } = props;
  const [to, setTo] = useState(library.newest);
  const changes = useLibraryChanges(one.id, library.name, to);
  const { work, said, setSaid, send, differences, newer } = useTake(props, to);
  const fits = changes.data?.fits;
  const busy = work.isPending;
  const button = `Use version ${sayCount(to)}`;
  return (
    <Sheet
      open
      kind="small"
      title={sayTitle(differences !== undefined, (library.newer?.length ?? 0) > 1, button)}
      about={library.display_name || library.name}
      dirty={false}
      busy={busy}
      onClose={onClose}
      onSubmit={() => { if (fits) send(); }}
      failure={!busy && sayFailure(work.error, to, library, newer)}
      footer={
        <>
          <Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button>
          {fits === false ? <Button type="button" onClick={() => one.open("source")}>Go to Source</Button> : <Button type="submit" disabled={!fits} busy={busy && "Testing and saving…"}>{button}</Button>}
        </>
      }
    >
      <Since id={one.id} newer={newer} />
      {differences ? <Different differences={differences} to={to} was={library.version} said={said} onSay={setSaid} /> : <Choose props={props} to={to} onTo={setTo} changes={changes} />}
    </Sheet>
  );
}

/** Takes a newer version of a library: what it means first, then the tests, then a new version of the automation. */
export function UseVersion(props: Props) {
  const { one, onClose } = props;
  if (!hasDraft(one.id, one.full.source)) return <UseSheet {...props} />;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Save or discard your changes first"
      description={`Source has changes of ${quoted(titleOf(one.row))} that are not saved. They would be lost when it takes a newer version of a library.`}
      confirmLabel="Go to Source"
      destructive={false}
      onConfirm={() => { onClose(); one.open("source"); }}
    />
  );
}
