import { useState } from "react";

import { latestVersion } from "@/api/changes";
import { useEditThreadEvent } from "@/api/portal/hooks";
import type { Written } from "@/api/portal/hooks/itemTalk";
import type { FeedbackTarget, ThreadEvent } from "@/api/portal/types";
import { CommentBody, type WorkRefs } from "@/components/feedback/CommentBody";
import { Note } from "@/components/ui/say";
import { whyNot } from "@/lib/discussion";
import type { Saved } from "@/lib/tasks";
import { Composer } from "./Composer";
import { begunFrom, editDraft } from "./drafts";

/** The people the server told about a message. Any other name in it is text. */
export function told(e: ThreadEvent): string[] {
  const raw = e.metadata?.["mentions"];
  return Array.isArray(raw) ? raw.filter((m): m is string => typeof m === "string") : [];
}

export const savedOf = (e: ThreadEvent): Saved<string | undefined> => ({ text: e.body ?? "", version: e.version });

interface ChangingProps {
  event: ThreadEvent;
  thread: string;
  target: FeedbackTarget;
  refs?: WorkRefs;
  onSaved: (saved: Saved<string | undefined>) => void;
  onDone: () => void;
}

/** The text of a comment being changed by whoever wrote it. */
export function Changing({ event: e, thread, target, refs, onSaved, onDone }: ChangingProps) {
  const edit = useEditThreadEvent();
  const [begun] = useState(() => begunFrom(e));
  // Once the writer knows of a newer text, saving replaces that.
  const [newest, setNewest] = useState<string>();
  const save = (said: Written) => edit.mutateAsync({ threadId: thread, eventId: e.id, version: newest ?? e.version, ...said }).then((saved) => {
    onSaved(savedOf(saved));
    onDone();
  });
  const sayWhy = (error: unknown) => {
    const newer = latestVersion(error);
    if (!newer) return `It was not saved: ${whyNot(error)} Your text is still here.`;
    setNewest(newer);
    return "It was not saved: this comment was changed somewhere else since you opened it. Your text is still here. Save again to replace that change with it.";
  };
  const since = begun !== e.version && !edit.isPending && !edit.isSuccess;
  return (
    <div className="mt-1 grid grid-cols-[minmax(0,1fr)] gap-2">
      {since && (
        <Note tone="warn" title="This comment was changed since you began to write.">
          <p>It now says the following. “Save” replaces it with your text below.</p>
          <div className="mt-2 max-h-60 overflow-auto rounded-md border bg-card px-3 py-2"><CommentBody body={e.body ?? ""} mentions={told(e)} plain={e.format === "plain"} refs={refs} /></div>
        </Note>
      )}
      <Composer
        changing
        plain={e.format === "plain"}
        focus
        target={target}
        draft={editDraft(e.id)}
        start={e.body ?? ""}
        over={begun}
        label="Change your comment"
        placeholder="Write a comment"
        send="Save"
        sayWhy={sayWhy}
        onSend={save}
        onCancel={onDone}
      />
    </div>
  );
}
