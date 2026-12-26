import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { againPrompts, takeEarlierText, useChangePrompt, usePromptVersion } from "@/api/prompts/prompts";
import type { PromptDetail, PromptVersion, PromptVersionText, SavedPrompt } from "@/api/prompts/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { Sheet } from "@/components/ui/sheet";
import { Loaded } from "@/pages/connections/parts";

const names = (v: Pick<PromptVersionText, "arguments">) => v.arguments.map((a) => a.name).join(", ") || "none";

/** The text of another version beside the one in use, and a way to use it again. */
export function CompareSheet({ prompt, version, onClose }: { prompt: PromptDetail; version: PromptVersion; onClose: () => void }) {
  const read = usePromptVersion(prompt.id, version.version);
  const [asking, setAsking] = useState(false);
  const waits = version.state === "waiting";
  const usable = prompt.can.edit && !waits && read.data !== undefined && read.data.content !== prompt.content;
  return (
    <Sheet
      open
      wide
      title={`Version ${version.version} and the current version`}
      onClose={onClose}
      dirty={false}
      footer={<>{usable && <Button type="button" variant="outline" onClick={() => setAsking(true)}>Restore this version…</Button>}<Button type="button" onClick={onClose}>Close</Button></>}
    >
      <Loaded from={read} what={`Version ${version.version}`}>{(text) => <Difference text={text} prompt={prompt} waits={waits} />}</Loaded>
      {asking && <UseAgain prompt={prompt} version={version.version} onClose={() => setAsking(false)} onDone={onClose} />}
    </Sheet>
  );
}

/** The older of the two comes first, so that what is underlined is what is new. */
function Difference({ text, prompt, waits }: { text: PromptVersionText; prompt: PromptDetail; waits: boolean }) {
  const [before, after] = waits ? [prompt, text] : [text, prompt];
  const other = names(before) !== names(after);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <p className="text-muted-foreground">{waits ? `Changes from the current version to version ${text.version}.` : `Changes from version ${text.version} to the current version.`}</p>
      <CompareText label="Text changes" before={before.content} after={after.content} />
      {other && <p>Input values before: {names(before)}. After: {names(after)}.</p>}
    </div>
  );
}

function UseAgain({ prompt, version, onClose, onDone }: { prompt: PromptDetail; version: number; onClose: () => void; onDone: () => void }) {
  const qc = useQueryClient();
  const use = useChangePrompt((no: number) => takeEarlierText(prompt.id, no, prompt.base_version));
  const said = (now: SavedPrompt) => {
    const undo = now.pending_version ? undefined : () => takeEarlierText(prompt.id, prompt.version);
    toastWithUndo(now.pending_version ? `Version ${now.pending_version} is waiting for approval` : `Version ${now.version} is now the current version`, undo, () => void againPrompts(qc));
  };
  const run = async () => {
    said(await use.mutateAsync(version).catch((e: Error) => { throw new Error(`The version could not be restored: ${e.message}`); }));
    onDone();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Restore version ${version}?`}
      description={<p>{prompt.library ? "It is saved as a new version and needs approval before it is used." : "It is saved as a new version. All other versions are kept."}</p>}
      confirmLabel="Restore version"
      busyLabel="Saving…"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}
