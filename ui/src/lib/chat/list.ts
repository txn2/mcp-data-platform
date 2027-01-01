import type { Chat } from "@/api/portal/chatTypes";

// How the chats of a person stand in their list (#3602).

/** Somebody else wrote in it, and the reader wants to know. */
export const isNew = (c: Pick<Chat, "unread" | "level">): boolean => c.unread > 0 && c.level !== "none";

export interface Sections {
  fresh: Chat[];
  projects: Chat[];
  people: Chat[];
}

/**
 * What is new on top, and the rest by what it is, each in the order of the
 * server: the latest first. `stays` is a chat that was new when it was opened:
 * it keeps its place while it is read.
 */
export function sectionsOf(chats: Chat[], stays?: string): Sections {
  const on = (c: Chat) => isNew(c) || c.id === stays;
  const rest = chats.filter((c) => !on(c));
  return { fresh: chats.filter(on), projects: rest.filter((c) => c.kind === "project"), people: rest.filter((c) => c.kind === "direct") };
}

/** The chat that is open is in the list too, also when nobody wrote in it yet. */
export const withOpen = (chats: Chat[] | undefined, open?: Chat): Chat[] | undefined => (!chats || !open || chats.some((c) => c.id === open.id) ? chats : [open, ...chats]);

const words = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

/** The chats whose name, or somebody in them, has the words that were typed. */
export function chatsNamed(chats: Chat[], typed: string): Chat[] {
  const sought = words(typed).split(/\s+/).filter(Boolean);
  return chats.filter((c) => {
    const said = words([c.name, ...c.people.flatMap((p) => [p.name, p.email])].join(" "));
    return sought.every((w) => said.includes(w));
  });
}

/** A project that nobody wrote in yet, as a chat in the list. */
export const emptyChat = ({ id, name }: { id: string; name: string }): Chat => ({
  id, name, kind: "project", people: [], people_count: 0, project: { id, name, archived: false }, unread: 0, named: false, read_seq: 0, level: "me", can: { write: true, moderate: false },
});
