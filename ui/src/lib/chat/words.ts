import type { AlertLevel, Chat, ChatMessage, ChatPerson } from "@/api/portal/chatTypes";
import { withoutMarks } from "@/lib/discussion";
import { splitBody } from "@/lib/mentions";
import { plural, sayHour, sayShortDate, sayWeekday } from "@/lib/values";

// What the pages of a chat say in the same words (#3602).

const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
// Rounded, since a day the clocks change is 23 or 25 hours long.
const daysAgo = (at: Date, now: Date) => Math.round((midnight(now) - midnight(at)) / 86_400_000);

/** The day above its messages: "Today", "Yesterday", "Monday, March 1". */
export function sayDayOf(at: Date, now = new Date()): string {
  const days = daysAgo(at, now);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  return `${sayWeekday(at)}${at.getFullYear() === now.getFullYear() ? "" : `, ${at.getFullYear()}`}`;
}

/** When the last message came, in a row of the list: "3:14 PM", "Yesterday", "Dec 3". */
export function sayRowTime(at: Date, now = new Date()): string {
  const days = daysAgo(at, now);
  if (days <= 0) return sayHour(at);
  return days === 1 ? "Yesterday" : sayShortDate(at, now);
}

/** The first word of a name, for where several stand in a row. An address stays whole. */
export const firstName = ({ name, email }: Pick<ChatPerson, "name" | "email">): string => (name.includes("@") ? name : name.trim().split(/\s+/)[0] || email);

const sayAnd = (names: string[]): string => (names.length < 2 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`);

/** "Sam is writing…", and for more than three that several are. */
export function sayWriting(people: ChatPerson[]): string {
  if (people.length === 0) return "";
  if (people.length > 3) return "Several people are writing…";
  return `${sayAnd(people.map(firstName))} ${people.length === 1 ? "is" : "are"} writing…`;
}

/** "Sam and Zoë are not in this chat, and will not see it." */
export const sayNotHere = (names: string[]): string => `${sayAnd(names)} ${names.length === 1 ? "is" : "are"} not in this chat, and will not see it.`;

const sayFiles = (files: number) => (files === 1 ? "A file" : plural(files, "file"));

/** The last message in a row of the list. Between two people it is clear who wrote it. */
export function sayLast({ last, kind, people_count }: Chat, names: Record<string, string> = {}): string {
  if (!last) return "No messages yet";
  const said = plainText(last.text, names) || (last.files > 0 ? sayFiles(last.files) : "Deleted message");
  if (last.mine) return `You: ${said}`;
  return kind === "direct" && people_count <= 2 ? said : `${firstName(last.by)}: ${said}`;
}

/** The other one of a chat between two people. */
export const otherOf = (c: Pick<Chat, "kind" | "people">): ChatPerson | undefined => (c.kind === "direct" && c.people.length === 1 ? c.people[0] : undefined);

/** Under the name of a chat. */
export function sayWhoIsHere(c: Chat, seen?: ChatMessage, now = new Date()): string {
  const other = otherOf(c);
  if (!other) return plural(c.people_count, "person", "people");
  if (c.why_not === "left" || other.left) return "No longer here";
  if (other.here) return "Has the portal open";
  if (!seen) return "Not here now";
  const at = new Date(seen.at);
  const day = sayRowTime(at, now);
  return `Last wrote ${daysAgo(at, now) <= 0 ? `at ${day}` : daysAgo(at, now) === 1 ? "yesterday" : `on ${day}`}`;
}

/** Who can read it, above the first message. */
export function sayWhoReads(c: Chat): string {
  if (c.kind === "project") return "The chat of this project. Everyone on its team can read and write here.";
  const other = otherOf(c);
  return other ? `Only you and ${firstName(other)}, and your assistants, can read this.` : `Only the ${c.people_count} of you, and your assistants, can read this.`;
}

/** Why nobody can write in it. */
export function sayWhyNot(c: Chat): string {
  if (c.why_not === "archived") return "This project is archived. Its chat can be read, and nobody can write in it.";
  if (c.why_not !== "left") return "You can read this chat, and not write in it.";
  const other = otherOf(c);
  return other ? `${other.name} no longer has an account. You can still read this chat.` : "Nobody else here has an account any longer. You can still read this chat.";
}

export const sayReplies = (n: number): string => plural(n, "reply", "replies");

/** The text of a message as a quote, with room to go on under it. */
export const quoteOf = (text: string): string => `${text.split("\n").map((l) => `> ${l}`).join("\n")}\n\n`;

/** A message in words alone: without its formatting, and with the names of who is named in it. */
export const plainText = (text: string, names: Record<string, string>): string =>
  withoutMarks(splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email] ?? s.email}` : s.text)).join("")).replace(/\s+/g, " ").trim();

/** What the reader is alerted about, as it is chosen and as it is said once it is. */
export const LEVELS: { value: AlertLevel; label: string; said: string }[] = [
  { value: "all", label: "Every message", said: "You are alerted about every message" },
  { value: "me", label: "Only when I am named", said: "You are alerted when someone names you" },
  { value: "none", label: "Nothing", said: "No alerts from here. It still shows what is new." },
];
