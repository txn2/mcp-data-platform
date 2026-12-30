import { useCallback, useEffect, useState } from "react";

import type { FeedbackTarget } from "@/api/portal/types";
import { LONGEST_MESSAGE } from "@/components/feedback/MentionTextarea";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { stillThere, useAttachments, type Ready } from "./attachments";

/** What is kept of a message that is not posted. */
interface Kept {
  text: string;
  files?: Ready[];
}

const some = (...lists: unknown[][]) => lists.some((l) => l.length > 0);

/**
 * The text and the files of a message that is being written. Both are kept
 * under `draft` for the person until it is posted or given up, also when the
 * page is closed.
 */
export function useWriting({ target, draft: key, start = "" }: { target: FeedbackTarget; draft: string; start?: string }) {
  const [kept] = useState((): Kept => readDraft<Kept>(key)?.value ?? { text: start });
  const [text, setText] = useState(kept.text);
  const files = useAttachments(target.type === "knowledge_page" ? target.id : "", stillThere(kept.files));
  const { ready, moving, busy, failed } = files;
  useEffect(() => {
    if (text === start && ready.length === 0) dropDraft(key);
    else keepDraft<Kept>(key, { text, files: ready });
  }, [key, text, start, ready]);
  const drop = useCallback(() => dropDraft(key), [key]);
  return {
    text,
    setText,
    files,
    /** There is something that would be lost. */
    changed: text.trim() !== start.trim() || some(ready, moving),
    empty: text.trim() === "" && !some(ready),
    /** Every file is there, and the text is not too long. */
    sendable: !busy && !failed && text.length <= LONGEST_MESSAGE,
    attachments: some(ready) ? { attachments: ready.map((f) => f.id) } : {},
    /** It was posted. What was typed while it was being sent stays. */
    posted: (sent: string) => {
      setText((now) => (now.startsWith(sent) ? now.slice(sent.length).trimStart() : now));
      files.posted();
      drop();
    },
    giveUp: () => {
      files.giveUp();
      setText(start);
      drop();
    },
  };
}
