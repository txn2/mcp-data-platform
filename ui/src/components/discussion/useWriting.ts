import { useCallback, useEffect, useState } from "react";

import { placeOf } from "@/api/portal/hooks/discussion";
import type { FeedbackTarget } from "@/api/portal/types";
import { LONGEST_MESSAGE } from "@/components/feedback/MentionTextarea";
import { countCharacters } from "@/lib/documentMarkdown";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { stillThere, useAttachments, type Attachments } from "./attachments";
import type { Kept } from "./drafts";
import { arrivedOnly, isWaiting, settled, withoutFiles } from "./placed";

/** What was kept, without the files that the server has deleted since. */
function openKept(key: string, start: string) {
  const { text, files = [], lost = [] } = readDraft<Kept>(key)?.value ?? { text: start };
  const there = stillThere(files);
  const gone = files.filter((f) => !there.includes(f));
  return { text: withoutFiles(arrivedOnly(text), gone), files: there, lost: [...lost, ...gone.map((f) => f.name)] };
}

interface WritingOf {
  target: FeedbackTarget;
  draft: string;
  start?: string;
  /** The text is not Markdown, so no picture stands in it. */
  plain?: boolean;
  /** Of a comment that is changed: the version it was begun from. */
  over?: string;
}

/** Whether the text waits for a picture that is to stand in it, and whether that is on its way. */
function waitingFor(text: string, takes: boolean, { busy, failed }: Attachments) {
  const waits = takes && isWaiting(text);
  return { waits, stuck: waits && !busy && !failed };
}

const some = (...lists: unknown[][]) => lists.some((l) => l.length > 0);

/**
 * The text and the files of a message that is being written. Both are kept
 * under `draft` for the person until it is posted or given up, also when the
 * page is closed.
 */
export function useWriting({ target, draft: key, start = "", plain = false, over }: WritingOf) {
  const [kept] = useState(() => openKept(key, start));
  const [text, setText] = useState(kept.text);
  const [lost, setLost] = useState(kept.lost);
  const page = placeOf(target);
  const files = useAttachments(page, kept.files);
  const { ready, moving, busy, failed } = files;
  // A picture that is there takes the place that was kept for it, also when a
  // text that was typed while it arrived still has that place.
  useEffect(() => setText((now) => settled(now, ready)), [ready, text]);
  useEffect(() => {
    if (text === start && ready.length === 0) dropDraft(key);
    else keepDraft<Kept>(key, { text, files: ready, lost, over });
  }, [key, text, start, ready, lost, over]);
  const drop = useCallback(() => dropDraft(key), [key]);
  const { waits, stuck } = waitingFor(text, page !== "" && !plain, files);
  return {
    text,
    setText,
    files,
    /** There is something that would be lost. */
    changed: text.trim() !== start.trim() || some(ready, moving),
    empty: text.trim() === "" && !some(ready),
    /** Every file is there, no picture is waited for, and the text is not too long. */
    sendable: ![busy, failed, waits].includes(true) && countCharacters(text) <= LONGEST_MESSAGE,
    /** What the writer has to know about its pictures. */
    notes: {
      lost,
      onSeen: () => setLost([]),
      /** The text waits for a picture that nothing uploads. */
      stuck,
      onClear: () => setText(arrivedOnly),
    },
    attachments: some(ready) ? { attachments: ready.map((f) => f.id) } : {},
    /** It was posted. What was typed while it was being sent stays. */
    posted: (sent: string) => {
      setText((now) => (now.startsWith(sent) ? now.slice(sent.length).trimStart() : now));
      files.posted();
      setLost([]);
      drop();
    },
    giveUp: () => {
      files.giveUp();
      setText(start);
      setLost([]);
      drop();
    },
  };
}
