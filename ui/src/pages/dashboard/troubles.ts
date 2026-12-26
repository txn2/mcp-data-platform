import { Bell, Mail, Plug, Search, Send, Server, Terminal, type LucideIcon } from "lucide-react";

import type { Attention, AttentionItem } from "@/api/admin/hooks/dashboard";
import { formatCount } from "@/lib/chart";
import { plural, sayDate, sayHour, sayWhen } from "@/lib/values";
import { apiPath, callsPath, deliveryPath, type TabId } from "./address";

// What needs attention, in words: what is wrong, what it means, and where it is
// shown. The server decides what is on the list.

export interface Trouble {
  key: string;
  icon: LucideIcon;
  tab: TabId;
  title: string;
  says: string;
  /** The button, and where it leads. */
  go: string;
  path: string;
}

/** "today at 2:52 PM", "on December 20 at 2:52 PM" */
export function sayAt(at: string, now = new Date()): string {
  const d = new Date(at);
  return `${d.toDateString() === now.toDateString() ? "today" : `on ${sayDate(d, now)}`} at ${sayHour(d)}`;
}

/** What a system is called, and what does not work without it. */
export const SYSTEMS: Record<string, { name: string; about: string; without: string }> = {
  database: { name: "Database", about: "Everything the platform stores", without: "Nothing can be saved or looked up." },
  query: { name: "Query engine", about: "Questions to the warehouse", without: "Questions to the warehouse fail." },
  object_storage: { name: "File storage", about: "Assets, resources and files of sites", without: "Files cannot be opened or saved." },
  idp: { name: "Sign-in", about: "The sign-in of your organization", without: "People who are signed out cannot sign in." },
  renderer: { name: "Preview images", about: "Small pictures of assets", without: "New assets have no picture." },
};

const ORDINALS = ["", "", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"];
const inHundred = (share: number) => Math.max(1, Math.round(share * 100));

function sayShare(share: number, name: string): string {
  if (share > 0.99) return `Every request to ${name} fails`;
  const n = Math.round(1 / share);
  if (n >= 2 && n <= 10 && Math.abs(share * n - 1) < 0.05) return `Every ${ORDINALS[n]} request to ${name} fails`;
  return `${inHundred(share)} in 100 requests to ${name} fail`;
}

const usually = (share: number) => (share === 0 ? "Before, none failed." : `Before, ${share < 0.005 ? "fewer than 1" : `about ${inHundred(share)}`} in 100 failed.`);

type Say = (item: AttentionItem) => Omit<Trouble, "key">;

const mail = (item: AttentionItem, title: string, says: string, status: string): Omit<Trouble, "key"> =>
  ({ icon: Mail, tab: "delivery", title, says, go: item.count === 1 ? "See the email" : "See the emails", path: deliveryPath(undefined, { st: status }) });

const newest = ({ at, count }: AttentionItem) => (at ? ` ${count === 1 ? "It was" : "The newest:"} ${sayAt(at)}.` : "");

const LAST_WEEK = "7d";
const LAST_HOUR = "1h";

const COPIES = { icon: Server, tab: "health" as const, go: "See the copies", path: "/admin/audit/health" };

const SAY: Record<string, Say> = {
  mail_not_answering: (i) => mail(i, "The mail server does not answer", `${plural(i.count ?? 0, "email waits", "emails wait")}.${i.most_tries ? ` Each is tried up to ${i.most_tries} times.` : ""}`, "pending"),
  mail_not_set_up: (i) => mail(i, i.mail_server === "off" ? "Email is turned off" : "No mail server is set up", `${plural(i.count ?? 0, "email waits", "emails wait")}.${i.kept_days ? ` After ${i.kept_days} days they are not sent any more.` : ""}`, "pending"),
  emails_not_sent: (i) => ({ ...mail(i, `${plural(i.count ?? 0, "email was", "emails were")} not sent`, `${i.reason_name ?? "The reason is beside each"}.${newest(i)}`, "failed"), path: deliveryPath(LAST_WEEK, { st: "failed" }) }),
  messages_not_sent: (i) => ({
    icon: Send, tab: "delivery", title: `${plural(i.count ?? 0, "message to a channel was", "messages to channels were")} not sent`, says: `${i.reason_name ?? "The reason is beside each"}.${newest(i)}`,
    go: i.count === 1 ? "See the message" : "See the messages", path: deliveryPath(LAST_WEEK, { st: "failed" }),
  }),
  not_indexed: ({ count = 0 }) => ({ icon: Search, tab: "indexing", title: `${plural(count, "item")} could not be indexed`, says: `Search finds ${count === 1 ? "it" : "them"} only when the words match.`, go: "See what failed", path: "/admin/audit/indexing" }),
  copy_memory: ({ count = 1 }) => ({ ...COPIES, title: `${count === 1 ? "One copy of the platform is" : `${count} copies of the platform are`} almost out of memory`, says: `${count === 1 ? "It" : "They"} may stop and start again.` }),
  copy_restarted: ({ count = 1, at, others = 0 }) => ({
    ...COPIES, title: `${count === 1 ? "One copy of the platform restarted" : `${count} copies of the platform restarted, the last`} ${at ? sayWhen(new Date(at)) : "just now"}`,
    says: others === 0 ? "No other copy was running." : `${plural(others, "other copy is", "other copies are")} running.`,
  }),
  system_not_answering: ({ name = "", at }) => ({
    icon: Server, tab: "health", title: `${SYSTEMS[name]?.name ?? name} does not answer`, says: `${at ? `Since ${sayAt(at).replace(/^on /, "").replace(/^today at /, "")}. ` : ""}${SYSTEMS[name]?.without ?? ""}`,
    go: "See what the platform depends on", path: "/admin/audit/health",
  }),
  connection_failing: ({ connection: c }) => {
    const { connection: name, requests, failed, usual, since } = c!;
    return { icon: Plug, tab: "api", title: sayShare(failed / Math.max(1, requests), name), says: `${since ? `It began ${sayAt(since)}. ` : ""}${usually(usual)}`, go: "See the requests", path: apiPath(LAST_HOUR, name) };
  },
  tool_failing: ({ tool: t }) => {
    const { tool, title, calls, failed, usual } = t!;
    return {
      icon: Terminal, tab: "mcp", title: `“${title || tool}” fails more often than usual`, says: `${formatCount(failed)} of ${plural(calls, "call")} failed in the last hour. Usually it is ${usual < 0.5 ? "none" : `about ${formatCount(Math.round(usual))}`}.`,
      go: failed === 1 ? "See the failed call" : "See the failed calls", path: callsPath(LAST_HOUR, { st: "failed", tool }),
    };
  },
};

/** A kind that this portal does not know, from a newer server, is still said. */
const OTHER: Say = ({ kind, count }) => ({ icon: Bell, tab: "mcp", title: "Something else needs attention", says: `The platform calls it “${kind.replace(/_/g, " ")}”${count ? ` and counts ${count}` : ""}.`, go: "See the events", path: "/admin/audit/events" });

export const sayTroubles = (items: AttentionItem[]): Trouble[] => items.map((item, i) => ({ key: `${item.kind}-${i}`, ...(SAY[item.kind] ?? OTHER)(item) }));

const PARTS = { connections: "connections", copies: "running copies", calls: "calls" };
const BECAUSE = { no_metrics: "without a metrics server", no_answer: "because the metrics server does not answer", not_recorded: "because calls are not recorded" };

const joined = (words: string[]) => (words.length < 2 ? (words[0] ?? "") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`);
const upper = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** What could not be checked, and why, or "". */
export function sayNotChecked(not: Attention["not_checked"]): string {
  const whys = [...new Set(not.map((n) => n.why))];
  return whys.map((why) => `${upper(joined(not.filter((n) => n.why === why).map((n) => PARTS[n.what])))} cannot be checked ${BECAUSE[why]}.`).join(" ");
}

/** What was looked at and is well. */
export function sayChecked(not: Attention["not_checked"]): string {
  const missed = not.map((n) => n.what);
  return joined([!missed.includes("connections") && "connections", "emails", "search", !missed.includes("calls") && "failed calls", !missed.includes("copies") && "every running copy"].filter((w): w is string => Boolean(w)));
}
