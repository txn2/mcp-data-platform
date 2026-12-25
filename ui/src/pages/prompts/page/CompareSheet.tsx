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
      title={`Version ${version.version} and the one in use`}
      onClose={onClose}
      dirty={false}
      footer={<>{usable && <Button type="button" variant="outline" onClick={() => setAsking(true)}>Use this text again…</Button>}<Button type="button" onClick={onClose}>Close</Button></>}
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
      <p className="text-muted-foreground">{waits ? `From the version in use to version ${text.version}.` : `From version ${text.version} to the version in use.`}</p>
      <CompareText label="What changed in the text" before={before.content} after={after.content} />
      {other && <p>It asked for: {names(before)}. Then for: {names(after)}.</p>}
    </div>
  );
}

function UseAgain({ prompt, version, onClose, onDone }: { prompt: PromptDetail; version: number; onClose: () => void; onDone: () => void }) {
  const qc = useQueryClient();
  const use = useChangePrompt((no: number) => takeEarlierText(prompt.id, no, prompt.base_version));
  const said = (now: SavedPrompt) => {
    const undo = now.pending_version ? undefined : () => takeEarlierText(prompt.id, prompt.version);
    toastWithUndo(now.pending_version ? `Version ${now.pending_version} is waiting for approval` : `Version ${now.version} is in use`, undo, () => void againPrompts(qc));
  };
  const run = async () => {
    said(await use.mutateAsync(version).catch((e: Error) => { throw new Error(`Nothing was changed: ${e.message}`); }));
    onDone();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Use the text of version ${version} again?`}
      description={<p>{prompt.library ? "It becomes the newest version, and has to be approved before anyone gets it." : "It becomes the newest version. The versions in between stay in the list."}</p>}
      confirmLabel="Use this text"
      busyLabel="Saving…"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}
