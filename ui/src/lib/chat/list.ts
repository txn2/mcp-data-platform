import type { Chat } from "@/api/portal/chatTypes";
import { compareNames, compareOrdinal } from "@/lib/sortByName";

// How the channels and the direct messages of a person stand in their list (#3602, #3611).

/** Somebody else wrote in it, and the reader wants to know. */
export const isNew = (c: Pick<Chat, "unread" | "level">): boolean => c.unread > 0 && c.level !== "none";

export const isChannel = (c: Pick<Chat, "kind">): boolean => c.kind !== "direct";

/** A channel where it stands in the list. */
export interface Channel {
  chat: Chat;
  /** How many of the projects it is in are above it. */
  depth: number;
  /** What tells its project from another one beside it of the same name. */
  apart?: string;
}

const DAY = { month: "short", day: "numeric", year: "numeric" } as const;
const created = (c: Chat, more = {}) => (c.project?.created_at ? `created ${new Date(c.project.created_at).toLocaleString("en-US", { ...DAY, ...more })}` : undefined);

/** From one of the same name a project is told by its key. Two of one name often have one key as well, and are told by the day they were created, or by the minute. */
const TELLS: ((c: Chat) => string | undefined)[] = [(c) => c.project?.key, (c) => created(c), (c) => created(c, { hour: "numeric", minute: "2-digit" })];

function apartFrom(chat: Chat, here: Chat[]): string | undefined {
  const same = here.filter((c) => c.name === chat.name);
  if (same.length < 2) return undefined;
  return (TELLS.find((tell) => new Set(same.map(tell)).size === same.length) ?? TELLS[TELLS.length - 1])?.(chat);
}

/**
 * General, and then the projects by name, each with those in it under it. What is
 * new moves none of them. One whose parent is not in the list stands at the top.
 */
export function channelsOf(chats: Chat[]): Channel[] {
  const projects = chats.filter((c) => c.kind === "project").sort((a, b) => compareNames(a.name, b.name) || compareOrdinal(a.id, b.id));
  const there = new Set(projects.map((c) => c.id));
  const parentOf = (c: Chat) => (c.project?.parent && there.has(c.project.parent) ? c.project.parent : "");
  const under = (parent: string, depth: number): Channel[] => {
    const here = projects.filter((c) => parentOf(c) === parent);
    return here.flatMap((chat) => [{ chat, depth, apart: apartFrom(chat, here) }, ...under(chat.id, depth + 1)]);
  };
  return [...chats.filter((c) => c.kind === "general").map((chat) => ({ chat, depth: 0 })), ...under("", 0)];
}

/** The chats with people, in the order of the server: the latest first. One that is open is there before somebody wrote in it. */
export function directOf(chats: Chat[], open?: Chat): Chat[] {
  const direct = chats.filter((c) => c.kind === "direct");
  return !open || open.kind !== "direct" || direct.some((c) => c.id === open.id) ? direct : [open, ...direct];
}

const words = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

/** The chats whose name, or somebody in them, has the words that were typed. */
export function chatsNamed(chats: Chat[], typed: string): Chat[] {
  const sought = words(typed).split(/\s+/).filter(Boolean);
  return chats.filter((c) => {
    const said = words([c.name, ...c.people.flatMap((p) => [p.name, p.email])].join(" "));
    return sought.every((w) => said.includes(w));
  });
}
