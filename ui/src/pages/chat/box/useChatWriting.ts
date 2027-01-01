import { useEffect, useState } from "react";

import type { Chat, ChatFile } from "@/api/portal/chatTypes";
import { BASE_URL } from "@/api/portal/client";
import { chatPath, wroteIn } from "@/api/portal/hooks/chats";
import { sendOnly } from "@/api/portal/hooks/projectHeader";
import { stillThere, useWaitingFiles, type FilePlace, type Ready } from "@/components/discussion/attachments";
import { LONGEST_MESSAGE } from "@/components/feedback/MentionTextarea";
import { countCharacters } from "@/lib/documentMarkdown";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { postForm } from "@/pages/resources/bulk/send";

/** The server encrypts a file of a chat between people, which it holds in memory for that. */
const MOST_BETWEEN_PEOPLE = 25 << 20;

/** The files of a chat's messages. One that is not sent is deleted after a day. */
const filesOf = ({ id: chat, kind }: Chat): FilePlace => ({
  most: kind === "direct" ? MOST_BETWEEN_PEOPLE : undefined,
  upload: async (f, { signal, onProgress }) => {
    const form = new FormData();
    form.set("file", f.file!, f.name);
    const { body, why } = await postForm(`${BASE_URL}${chatPath(chat, "/files")}`, form, onProgress, undefined, signal);
    const file = body as Partial<ChatFile>;
    if (why !== undefined || !file.id) throw new Error(why ?? "The file could not be added.");
    return { id: file.id, chat: file as ChatFile };
  },
  forget: (files) => Promise.all(files.map((f) => sendOnly(chatPath(chat, `/files/${encodeURIComponent(f.id)}`), { method: "DELETE" }))),
});

interface Kept {
  text: string;
  files?: Ready[];
}

export interface Written {
  text: string;
  files: ChatFile[];
}

/** The text and the files of a message that is being written. Both are kept under `key` until it is sent. */
export function useChatWriting(chat: Chat, key: string, start = "") {
  const [kept] = useState(() => readDraft<Kept>(key)?.value ?? { text: start });
  const [text, setText] = useState(kept.text);
  const files = useWaitingFiles(filesOf(chat), stillThere(kept.files));
  const { ready, moving, busy, failed } = files;
  useEffect(() => {
    if (text === start && ready.length === 0) dropDraft(key);
    else keepDraft<Kept>(key, { text, files: ready });
  }, [key, text, start, ready]);
  const empty = text.trim() === "" && ready.length === 0;
  return {
    text,
    setText,
    files,
    changed: text.trim() !== start.trim() || ready.length + moving.length > 0,
    /** There is something to send, every file is there, and the text is not too long. */
    sendable: !empty && !busy && !failed && countCharacters(text) <= LONGEST_MESSAGE,
    written: (): Written => ({ text: text.trim(), files: ready.flatMap((f) => f.chat ?? []) }),
    sent: () => {
      setText(start);
      files.posted();
      dropDraft(key);
      wroteIn(chat.id);
    },
    giveUp: () => {
      files.giveUp();
      setText(start);
      dropDraft(key);
    },
  };
}
