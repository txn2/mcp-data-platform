import { useState, type ReactNode } from "react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { undoOf } from "@/api/portal/hooks/insights";
import { useCorrectMemory, useMemoryRecord, useRefreshMemories, type MemoryDetail } from "@/api/portal/hooks/memories";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { messageOf } from "../parts/sending";
import { KIND } from "./words";

const TEXT_MIN = 10;
const TEXT_MAX = 4000;

const checkText = (text: string) => ([...text.trim()].length < TEXT_MIN ? `Write at least ${TEXT_MIN} characters, so that your assistant understands it later.` : "");

function Fields({ memory, onClose }: { memory: MemoryDetail; onClose: () => void }) {
  const correct = useCorrectMemory();
  const refresh = useRefreshMemories();
  const [text, setText] = useState(memory.text);
  const [kind, setKind] = useState(memory.kind);
  const [failure, setFailure] = useState<ReactNode>(null);
  const dirty = text !== memory.text || kind !== memory.kind;
  useUnsavedChangesGuard(dirty);
  const save = () => {
    setFailure(null);
    correct.mutateAsync({ memory, text: text.trim(), kind }).then(
      (saved) => {
        onClose();
        toastWithUndo("Saved. Your assistant uses it as it is now", undoOf(saved.undo), refresh);
      },
      (error: Error) => setFailure(<><b>It was not saved.</b> {changedSince(error) ? "Your assistant changed this memory while you were writing. Copy your text, close this, and look at it again." : messageOf(error)}</>),
    );
  };
  const kinds = memory.kinds ?? [memory.kind];
  return (
    <Sheet
      open
      onClose={onClose}
      title="Correct this memory"
      dirty={dirty}
      busy={correct.isPending}
      failure={failure}
      onSubmit={save}
      footer={<><Button type="button" variant="outline" disabled={correct.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={correct.isPending && "Saving…"}>{failure ? "Try again" : "Save"}</Button></>}
    >
      <TextAreaField label="What to remember" required missing="Write what your assistant should remember." rows={6} value={text} onChange={setText} max={TEXT_MAX} check={checkText} help="Write it the way you would explain it to a new colleague." />
      <RadioField label="Kind" value={kind} onChange={setKind} options={kinds.map((k) => ({ value: k, label: KIND[k].word, help: KIND[k].help }))} />
    </Sheet>
  );
}

/** Corrects what the assistant remembers. The form opens with what it remembers now. */
export function CorrectMemory({ id, onClose }: { id: string; onClose: () => void }) {
  const { data, isError, refetch } = useMemoryRecord(id);
  if (data) return <Fields memory={data} onClose={onClose} />;
  return (
    <Sheet open onClose={onClose} dirty={false} title="Correct this memory" footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {isError ? <NotLoaded small what="This memory" onRetry={() => void refetch()} /> : <Loading />}
    </Sheet>
  );
}
