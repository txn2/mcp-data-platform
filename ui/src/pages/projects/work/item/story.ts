import type { ItemConversation } from "@/api/portal/hooks/itemTalk";
import { readWorkVersion, type Epic, type WorkChange, type WorkState } from "@/api/portal/hooks/work";
import { did, type Actor, type HistoryEntry, type SentencePart } from "@/lib/discussion";
import { sayDay, short, stateOf } from "../workWords";

// The history of a work item or an epic, and what people say about it, as one
// list (#3320, #3321).

export interface Told {
  id: string;
  epic: boolean;
  epics: Epic[];
  whoIs: (email: string, agent?: boolean) => Actor;
}

type Said = Pick<HistoryEntry, "kind" | "did" | "what" | "before" | "after" | "read">;

const STATUS: Record<string, string> = { open: "reopened the epic", closed: "closed the epic", active: "reactivated the epic", archived: "archived the epic" };

const day = (value: string) => (value ? sayDay(value) : "");

function textSaid({ from, to }: WorkChange, { id }: Told, what: "title" | "description"): Said {
  const part = what === "title" ? "title" : "body";
  const read = () => Promise.all([readWorkVersion(id, from), readWorkVersion(id, to)]).then(([a, b]) => ({ before: a[part], after: b[part] }));
  return { kind: "field", did: did`changed the ${what}`, what, read };
}

function personSaid({ from, to }: WorkChange, { epic, whoIs }: Told): Said {
  const name = (email: string) => (email ? (whoIs(email).you ? "You" : whoIs(email).name || email) : "");
  const words = (): SentencePart[] => {
    if (!to) return epic ? did`removed the owner` : did`removed the assignee`;
    const said = name(to) === "You" ? "you" : name(to);
    return epic ? did`made ${said} the owner` : did`assigned it to ${said}`;
  };
  return { kind: "field", did: words(), what: "person", before: name(from), after: name(to) };
}

/** What each change says. Anything the server adds later is said plainly. */
const SAY: Record<string, (c: WorkChange, told: Told) => Said> = {
  work_created: () => ({ kind: "state", did: did`created this work item` }),
  epic_created: () => ({ kind: "state", did: did`created this epic` }),
  work_state: ({ from, to }) => ({ kind: "state", did: did`moved it to ${stateOf(to as WorkState).title}`, what: "state", before: stateOf(from as WorkState).title, after: stateOf(to as WorkState).title }),
  epic_status: ({ to }) => ({ kind: "state", did: did`${STATUS[to] ?? "changed the status"}` }),
  work_archived: () => ({ kind: "state", did: did`archived it` }),
  work_restored: () => ({ kind: "state", did: did`restored it from the archive` }),
  work_assigned: personSaid,
  epic_owner: personSaid,
  work_due: ({ from, to }) => ({ kind: "field", did: to ? did`set the due date to ${day(to)}` : did`removed the due date`, what: "day", before: day(from), after: day(to) }),
  work_moved: ({ from, to }, { epics }) => {
    const name = (id: string) => epics.find((e) => e.id === id || e.reference === id)?.title ?? "a deleted epic";
    return { kind: "field", did: did`moved it to the epic ${short(name(to))}`, what: "epic", before: name(from), after: name(to) };
  },
  work_renamed: (c, told) => textSaid(c, told, "title"),
  epic_renamed: (c, told) => textSaid(c, told, "title"),
  work_described: (c, told) => textSaid(c, told, "description"),
  epic_described: (c, told) => textSaid(c, told, "description"),
};
SAY.epic_due = SAY.work_due!;

export function changesOf(history: WorkChange[] = [], told: Told): HistoryEntry[] {
  return history.map((c, i) => ({
    id: `change-${c.at}-${i}`,
    at: c.at,
    who: told.whoIs(c.actor, c.agent),
    ...(SAY[c.action]?.(c, told) ?? { kind: "field", did: did`changed it` }),
  }));
}

const SPOKEN = ["comment", "reply", "rating", "validation_result"];

export function talkOf(conversations: ItemConversation[], whoIs: Told["whoIs"]): HistoryEntry[] {
  return conversations.flatMap((c) => {
    const messages = c.events.filter((e) => SPOKEN.includes(e.event_type) && e.body && !e.deleted_at).map((e) => ({ id: e.id, at: e.created_at, who: whoIs(e.author_email), text: e.body! }));
    if (messages.length === 0) return [];
    const last = messages[messages.length - 1]!;
    const settled = c.status === "resolved" || c.status === "wont_fix" ? [...c.events].reverse().find((e) => e.event_type === "resolution") : undefined;
    return [{ id: c.id, at: last.at, who: messages[0]!.who, kind: "talk", did: [], talk: { messages, ...(settled && { resolved: { who: whoIs(settled.author_email), at: settled.created_at } }) } }];
  });
}
