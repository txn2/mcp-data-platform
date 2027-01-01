import type { ChatFile } from "@/api/portal/chatTypes";
import { readDraft } from "@/lib/drafts";

// What is written in a chat and not sent is kept as every other draft is: for
// the person in this browser, until they sign out.

export const chatDraft = (chat: string) => `chat:${chat}`;
export const threadDraft = (chat: string, message: string) => `chat-thread:${chat}:${message}`;
export const changeDraft = (message: string) => `chat-change:${message}`;

/** What of a chat's draft is read outside the box. */
interface KeptDraft {
  text: string;
  files?: { chat?: ChatFile }[];
}

/** What is written in a chat and not sent, for its row in the list. */
export function draftIn(chat: string): string {
  const kept = readDraft<KeptDraft>(chatDraft(chat))?.value;
  return kept?.text.trim() || (kept?.files?.length ? "A file" : "");
}
