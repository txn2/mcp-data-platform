import { useState, type ReactNode } from "react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { undoOf } from "@/api/portal/hooks/insights";
import { useCorrectMemory, useMemoryRecord, useRefreshMemories, type MemoryDetail } from "@/api/portal/hooks/memories";
import { PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { messageOf } from "../parts/sending";
import { KIND } from "./words";

const TEXT_MIN = 10;
const TEXT_MAX = 4000;

const checkText = (text: string) => ([...text.trim()].length < TEXT_MIN ? `Write at least ${TEXT_MIN} characters, so that your assistant can use it.` : "");

/** Why a save was refused because the memory is another one by now. */
function Meanwhile({ by }: { by?: string }) {
  const me = useAuthStore((s) => s.user?.email);
  // The assistant changes a memory in its owner's name.
  const someoneElse = by && by.toLowerCase() !== me?.toLowerCase();
  return <>{someoneElse ? <PersonName email={by} /> : "Your assistant"} changed this memory in the meantime. Copy your text, then close this window to see the latest version.</>;
}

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
        toastWithUndo("Saved", undoOf(saved.undo), refresh);
      },
      (error: Error) => {
        const since = changedSince(error);
        setFailure(<><b>Your changes could not be saved.</b> {since ? <Meanwhile by={since.by} /> : messageOf(error)}</>);
      },
    );
  };
  const kinds = memory.kinds ?? [memory.kind];
  return (
    <Sheet
      open
      onClose={onClose}
      title="Edit memory"
      dirty={dirty}
      busy={correct.isPending}
      failure={failure}
      onSubmit={save}
      footer={<><Button type="button" variant="outline" disabled={correct.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={correct.isPending && "Saving…"}>{failure ? "Try again" : "Save"}</Button></>}
    >
      <TextAreaField label="Memory" required missing="Enter what your assistant should remember." rows={6} value={text} onChange={setText} max={TEXT_MAX} check={checkText} help="Write a short, clear statement." />
      <RadioField label="Type" value={kind} onChange={setKind} options={kinds.map((k) => ({ value: k, label: KIND[k].word, help: KIND[k].help }))} />
    </Sheet>
  );
}

/** Corrects what the assistant remembers. The form opens with what it remembers now. */
export function CorrectMemory({ id, onClose }: { id: string; onClose: () => void }) {
  const { data, isError, refetch } = useMemoryRecord(id);
  if (data) return <Fields memory={data} onClose={onClose} />;
  return (
    <Sheet open onClose={onClose} dirty={false} title="Edit memory" footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {isError ? <NotLoaded small what="This memory" onRetry={() => void refetch()} /> : <Loading />}
    </Sheet>
  );
}
