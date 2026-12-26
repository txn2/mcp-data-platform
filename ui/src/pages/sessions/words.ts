import type { SessionKind, SessionRow } from "@/api/portal/hooks/sessions";
import { formatUser } from "@/lib/formatUser";
import { plural } from "@/lib/values";

/** Where the sessions of this list are: the reader's own, or everyone's. */
export const sessionsRoute = (all: boolean) => (all ? "/admin/sessions" : "/activity/sessions");
export const sessionPath = (all: boolean, id: string) => `${sessionsRoute(all)}/${encodeURIComponent(id)}`;

/** Each kind as a choice, what it is, and as the page of one session says it. */
export const KINDS: Record<SessionKind, { word: string; help: string; was: string }> = {
  agent: { word: "Assistant", help: "A conversation between a person and an assistant", was: "Assistant" },
  portal: { word: "Portal", help: "A tool that was run in the portal", was: "Portal action" },
  script: { word: "Automation", help: "A run of an automation", was: "Automation run" },
  transport: { word: "Other", help: "A program that did not send a session ID", was: "Program without a session ID" },
};

/** "1 asset, 2 insights", or "" when nothing was saved. */
export const saySaved = ({ assets, insights }: Pick<SessionRow, "assets" | "insights">): string =>
  [assets > 0 && plural(assets, "asset"), insights > 0 && plural(insights, "insight")].filter(Boolean).join(", ");

/** A person by name, a key or an automation by its own. */
export const sayCaller = (caller: string, nameOf: (email: string) => string): string => {
  if (!caller) return "Unknown";
  return caller.includes("@") ? nameOf(caller) : formatUser(caller);
};

/** How an insight that a session saved stands, in the words of its own page. */
export const INSIGHT: Record<string, string> = { pending: "Waiting for approval", approved: "Approved", applied: "Applied", rejected: "Declined", superseded: "Outdated" };
