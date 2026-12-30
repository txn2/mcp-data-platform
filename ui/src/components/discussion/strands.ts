import { isSettled, type ItemConversation } from "@/api/portal/hooks/itemTalk";
import type { ThreadEvent } from "@/api/portal/types";
import type { HistoryEntry } from "@/lib/discussion";
import { compareOrdinal } from "@/lib/sortByName";

// What people say about one item, as comments with their replies (#3596).

/** A comment and the replies under it, in the order they were written. */
export interface Strand {
  /** The thread it is on the server. */
  id: string;
  root: ThreadEvent;
  replies: ThreadEvent[];
  settled?: { by: string; at: string };
}

const SPOKEN = new Set<string>(["comment", "reply", "rating", "validation_result", "approval", "rejection"]);
const isSaid = (e: ThreadEvent) => SPOKEN.has(e.event_type) && Boolean(e.body || e.files?.length || e.rating != null || e.deleted_at);

/** What is still to be seen of what was said. A deleted comment keeps its place while its files are there. */
const stays = (e: ThreadEvent) => !e.deleted_at || Boolean(e.files_kept);

function strandOf(c: ItemConversation, shown: (e: ThreadEvent) => boolean): Strand | null {
  const events = [...c.events].sort((a, b) => compareOrdinal(a.created_at, b.created_at));
  const [root, ...later] = events.filter((e) => isSaid(e) && shown(e));
  if (!root) return null;
  const replies = later.filter(stays);
  if (!stays(root) && replies.length === 0) return null;
  const done = isSettled(c) ? events.filter((e) => e.event_type === "resolution" && shown(e)).pop() : undefined;
  return { id: c.id, root, replies, ...(done && { settled: { by: done.author_email, at: done.created_at } }) };
}

/** The comments, the newest first. `shown` leaves out what came while the page was read. */
export const strandsOf = (conversations: ItemConversation[], shown: (e: ThreadEvent) => boolean): Strand[] =>
  conversations.flatMap((c) => strandOf(c, shown) ?? []).sort((a, b) => compareOrdinal(b.root.created_at, a.root.created_at) || compareOrdinal(b.id, a.id));

/** How many comments and replies are there to read. */
export const countOf = (strands: Strand[]): number => strands.reduce((n, s) => n + [s.root, ...s.replies].filter((e) => !e.deleted_at).length, 0);

/** Everybody who wrote, the last first, each once. */
export function writersOf(strands: Strand[]): string[] {
  const said = strands.flatMap((s) => [s.root, ...s.replies]).sort((a, b) => compareOrdinal(b.created_at, a.created_at));
  return [...new Set(said.map((e) => e.author_email.toLowerCase()).filter(Boolean))];
}

/** What others wrote that the reader has not been shown. */
export const waitingOf = (conversations: ItemConversation[], shown: (e: ThreadEvent) => boolean): ThreadEvent[] =>
  conversations.flatMap((c) => c.events).filter((e) => isSaid(e) && !e.deleted_at && !shown(e));

/** Whether every word is in what was said, or in the name of who said it. */
export function says({ root, replies }: Strand, typed: string, nameOf: (email: string) => string): boolean {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);
  const text = [root, ...replies].filter((e) => !e.deleted_at).map((e) => `${nameOf(e.author_email)} ${e.body ?? ""} ${(e.files ?? []).map((f) => f.name).join(" ")}`).join(" ").toLowerCase();
  return words.every((w) => text.includes(w));
}

/** The text of a comment without its marks, for one line. */
export const inOneLine = (body: string): string => body.replace(/\]\([^)]*\)/g, "").replace(/[*`[\]]+|(?<!\w)_+|_+(?!\w)/g, "").replace(/^[#>\s]+|[|\n]+/gm, " ").replace(/\s+/g, " ").trim();

/** One thing in the list: a comment, or the changes made between two comments. */
export type Listed = { kind: "strand"; id: string; strand: Strand } | { kind: "changes"; id: string; entries: HistoryEntry[] };

/** Comments and changes in one list, the newest first or the oldest. Changes with no comment between them stand together. */
export function listed(strands: Strand[], changes: HistoryEntry[], oldest: boolean): Listed[] {
  const all: { at: string; strand?: Strand; entry?: HistoryEntry }[] = [
    ...strands.map((strand) => ({ at: strand.root.created_at, strand })),
    ...changes.map((entry) => ({ at: entry.at, entry })),
  ];
  // By the time itself: the two come from different places and are not written alike.
  all.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  if (oldest) all.reverse();
  const out: Listed[] = [];
  for (const { strand, entry } of all) {
    const last = out[out.length - 1];
    if (strand) out.push({ kind: "strand", id: strand.id, strand });
    else if (last?.kind === "changes") last.entries.push(entry!);
    else out.push({ kind: "changes", id: `changes-${entry!.id}`, entries: [entry!] });
  }
  return out;
}
