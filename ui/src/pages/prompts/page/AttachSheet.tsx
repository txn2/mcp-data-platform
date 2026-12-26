import { useState } from "react";

import { attachFiles, detachFiles, useAgainFiles, useChangeFiles } from "@/api/prompts/files";
import type { PromptDetail } from "@/api/prompts/types";
import { toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { fileHelp, fileSource } from "../parts/fileSource";
import { quoted } from "../parts/words";

/** Attaches files of Resources. What is refused stays chosen, with why. */
export function AttachSheet({ prompt, attached, onClose }: { prompt: PromptDetail; attached: string[]; onClose: () => void }) {
  const [files, setFiles] = useState<PickItem[]>([]);
  const [refused, setRefused] = useState<{ file: string; why: string }[]>([]);
  const attach = useChangeFiles(prompt.id, (ids: string[]) => attachFiles(prompt.id, ids));
  const again = useAgainFiles(prompt.id);
  const save = () => attach.mutate(files.map((f) => f.id), {
    onSuccess: (result) => {
      if (result.done.length > 0) toastWithUndo(`${plural(result.done.length, "file")} attached`, () => detachFiles(prompt.id, result.done), again);
      setRefused(result.refused);
      setFiles(files.filter((f) => !result.done.includes(f.id)));
      if (result.refused.length === 0) onClose();
    },
  });
  const nameOf = (id: string) => quoted(files.find((f) => f.id === id)?.name ?? "This file");
  return (
    <Sheet
      open
      kind="small"
      title="Attach files"
      onClose={onClose}
      dirty={files.length > 0}
      busy={attach.isPending}
      onSubmit={save}
      failure={refused.length > 0 && <Note tone="error" title={refused.length === 1 ? "One file could not be attached" : `${refused.length} files could not be attached`}>{refused.map((r) => <p key={r.file}>{nameOf(r.file)}: {r.why}</p>)}</Note>}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={attach.isPending && "Attaching…"}>Attach</Button></>}
    >
      <PickManyField label="Files from Resources" required missing="Select a file." help={fileHelp(prompt.scope)} source={fileSource({ ...prompt, attached })} value={files.map((f) => f.id)} onChange={(_, items) => { setFiles(items); setRefused([]); }} />
    </Sheet>
  );
}
