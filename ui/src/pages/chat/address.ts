// The addresses of a chat (#3602): on the page Chat, or in the Discussions of
// its project, with what is open beside it.

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What an address says is open. */
export interface Place {
  /** The message whose thread is open. */
  thread: string;
  /** About is open. */
  about: boolean;
  /** The message to go to. */
  message: string;
  /** New message is open: "1", or the address of somebody to write to. */
  start: string;
}

const split = (path: string) => new URL(path, "http://portal");

export function placeIn(path: string): Place {
  const { searchParams: q, hash } = split(path);
  const thread = q.get("thread") ?? "";
  return { thread, about: !thread && q.get("about") === "1", message: /^#message-(.+)$/.exec(hash)?.[1] ?? "", start: q.get("new") ?? "" };
}

/** The chat that is open on the page Chat. "" for none. */
export function chatIn(route: string): string {
  const id = /^\/chat\/([^/]+)$/.exec(route)?.[1] ?? "";
  try {
    return decodeURIComponent(id);
  } catch {
    // Somebody typed it. There is no such chat, and the page says so.
    return id;
  }
}

export const CHAT = "/chat";
/** One chat, or the list without one. */
export const toChat = (id: string): string => (id ? `${CHAT}/${encodeURIComponent(id)}` : CHAT);
/** The chat of a project, where the rest of the project is. */
export const toProjectChat = (project: string): string => `/projects/${encodeURIComponent(project)}/discussions/chat`;

/** An address of a chat with something open in it. */
export function opened(base: string, { thread, about, message }: Partial<Pick<Place, "thread" | "about" | "message">> = {}): string {
  const q = thread ? `?${new URLSearchParams({ thread })}` : about ? "?about=1" : "";
  return `${base}${q}${message ? `#message-${message}` : ""}`;
}

/** What is open beside the chat, as one word. "" for nothing. */
export const besideOf = ({ thread, about }: Partial<Pick<Place, "thread" | "about">>): string => (thread ? `thread ${thread}` : about ? "about" : "");

/** Something is open beside the chat. */
export const isBeside = (place: Place): boolean => besideOf(place) !== "";

/** The chat alone is open, and no message of it is named. */
export const isBare = (place: Place): boolean => !isBeside(place) && place.message === "";
