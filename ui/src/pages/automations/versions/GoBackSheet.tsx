import { useState } from "react";

import { refusalsOf } from "@/api/automations/code";
import { useVersionFlow } from "@/api/automations/flow";
import { useAutomationsChanged } from "@/api/automations/list";
import { useWork } from "@/api/automations/one";
import { restoreVersion } from "@/api/automations/versions";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";
import { SavedSince, sayNewer } from "../parts/SavedSince";
import { useReadVersion } from "../parts/useReadVersion";
import { hasDraft } from "../code/draft";
import { Refusals } from "../code/Refusals";
import { sayHeld } from "../code/Results";
import type { One } from "../page/useOne";
import { titleOf, whyNot } from "../words";
import { ChangedSteps } from "./DoesCard";
import { useNewest } from "./useNewest";
import { toShown } from "./versionLinks";

const SUMMARY_MAX = 500;

const sayUndone = (version: number, now: number) => `What ${version + 1 === now ? `version ${sayCount(now)}` : `versions ${sayCount(version + 1)} ${version + 2 === now ? "and" : "to"} ${sayCount(now)}`} changed is undone.`;

const ofLibrary = (made: string) => [`${made} It is the newest one from now on.`, "Automations that use this library keep the version that they load."];

function ofAutomation(made: string, { row: { owner }, nameOf }: One, waits: boolean) {
  const other = owner && nameOf(owner) !== "You" ? `, not with the access of ${nameOf(owner)}` : "";
  return [`${made} ${waits ? "It runs when a release of the application holds it." : "It runs from now on."}`, `It runs with your access${other}.`, "Its name, files and memory stay as they are."];
}

function Effects({ one, version, now }: Pick<Props, "one" | "version"> & { /** The newest one. */ now: number }) {
  const { id, row } = one;
  const { waitsForRelease } = useNewest(one);
  const made = `Version ${sayCount(now + 1)} is made with the code and the run form of version ${sayCount(version)}.`;
  const [first, ...rest] = row.library ? ofLibrary(made) : ofAutomation(made, one, waitsForRelease);
  const flow = useVersionFlow(id, row.library ? undefined : version, now).data;
  return (
    <>
      <ul className="list-disc pl-5 wrap-anywhere">{[first, sayUndone(version, now), ...rest, "All versions stay in the list."].map((line) => <li key={line}>{line}</li>)}</ul>
      {flow?.nodes.some((n) => n.change) && <div className="rounded-md border px-3 py-2"><p className="font-semibold">What it does then</p><ChangedSteps flow={flow} /></div>}
    </>
  );
}

interface Props {
  one: One;
  version: number;
  onClose: () => void;
}

/** Makes a new version out of an old one. */
export function GoBackSheet({ one, version, onClose }: Props) {
  const { id, row, full, go } = one;
  const read = useReadVersion(id, full.contract.version);
  const now = read.version;
  const [said, setSaid] = useState("");
  const work = useWork();
  const after = useAutomationsChanged();
  if (hasDraft(id, full.source)) {
    return (
      <ConfirmDialog
        open
        onOpenChange={(open) => { if (!open) onClose(); }}
        title="Save or discard your changes first"
        description={`Your changes in Source are not saved. Going back to version ${sayCount(version)} would lose them.`}
        confirmLabel="Go to Source"
        destructive={false}
        onConfirm={() => { onClose(); one.open("source"); }}
      />
    );
  }
  const refusals = refusalsOf(work.error);
  const summary = said.trim();
  const send = () => {
    if (!summary) return;
    work.mutate(async () => {
      const made = await restoreVersion(id, version, now, { change_summary: summary, user_agreed: true }).catch(async (err: unknown) => {
        if (!(await read.caughtSave(err))) throw err;
      });
      if (!made) return;
      onClose();
      go(toShown(one, null), { replace: true });
      if (made.version === now) return toastWithUndo("Nothing was changed: the code is the same", undefined, after);
      const calls = made.handler_approval;
      toastWithUndo(`Version ${sayCount(made.version)} is saved, with the code of version ${sayCount(version)}${calls && !calls.approved ? `. ${sayHeld(calls)}` : ""}`, () => restoreVersion(id, now, made.version, { change_summary: `It is version ${now} again.`, user_agreed: true }), after);
    });
  };
  const busy = work.isPending;
  const failure = () => {
    if (refusals[0]) return <Note tone="error" title={`Version ${sayCount(version)} cannot run now. ${refusals[0].title}`}><Refusals refusals={refusals} /><p>Version {sayCount(now)} stays. To use a part of the old code, copy it and change it in Source.</p></Note>;
    return <Note tone="error" title="It was not changed">{whyNot(work.error)}</Note>;
  };
  return (
    <Sheet
      open
      kind="small"
      title={`Go back to version ${sayCount(version)}?`}
      about={titleOf(row)}
      dirty={said !== ""}
      busy={busy}
      onClose={onClose}
      onSubmit={send}
      failure={work.isError ? failure() : read.newer && sayNewer(read.newer)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Checking and saving…"}>Go back to version {sayCount(version)}</Button></>}
    >
      {read.newer && <SavedSince id={id} newer={read.newer} />}
      <Effects one={one} version={version} now={now} />
      <TextAreaField label="What is different" required missing="Write what changes." help="It is shown in the list of versions and in the overview." max={SUMMARY_MAX} rows={3} value={said} onChange={setSaid} />
    </Sheet>
  );
}
