import type { Delivery, DeliveryPage, DeliveryReason, DeliveryStatus } from "@/api/admin/hooks/deliveries";
import type { Tone } from "@/lib/status";
import { sayDateAndHour } from "@/lib/values";
import { userPage } from "@/lib/peopleWords";

// What the Delivery history calls things.

export const STATUS: Record<DeliveryStatus, { word: string; tone: Tone; help: string }> = {
  failed: { word: "Failed", tone: "bad", help: "The message was not sent. No further attempts are made" },
  pending: { word: "Waiting", tone: "wait", help: "The message is scheduled or waiting for the next attempt" },
  sending: { word: "Sending", tone: "go", help: "The message is being sent to the mail server or channel" },
  sent: { word: "Sent", tone: "ok", help: "The mail server or channel accepted the message" },
};

export const KINDS: Record<string, string> = {
  share: "Shared items",
  comment: "Comments and replies",
  mention: "Mentions in comments",
  approval: "Approval requests and decisions",
  alert: "Alerts for storage, webhooks, databases and changed APIs",
  script_run: "Failed scheduled runs",
  connection_auth: "Connections that need a new sign-in",
  verification: "“Verified” marks that expire soon",
  channel: "Channel messages of automations and people",
  message: "Direct messages between people",
  review_queue: "Insights waiting for review",
  account: "Changes to sign-in methods. Always sent",
};

const NTH = ["first", "second", "third", "fourth", "fifth"];
const nth = (n: number) => NTH[n - 1] ?? `${n}th`;
const upper = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

function sayWaiting({ digest, tries, next_at: next }: Delivery, mail: "ready" | "off" | "none", channel: boolean): string {
  if (mail !== "ready" && !channel) return "Waiting for a mail server";
  const when = next ? sayDateAndHour(new Date(next)) : "soon";
  if (digest) return `In the daily summary: ${when}`;
  return `${upper(nth(tries + 1))} attempt: ${when}`;
}

/** What happened to a message, in a few words. */
export function sayWhat(d: Delivery, mail: "ready" | "off" | "none"): string {
  if (d.status === "failed") return d.reason_name || "Not recorded";
  if (d.status === "sending") return "Being sent";
  if (d.status === "pending") return sayWaiting(d, mail, !d.to);
  if (d.tries > 1) return `On the ${nth(d.tries)} attempt`;
  return d.digest ? "In a daily summary" : "On the first attempt";
}

/** Where a failure is repaired, and what that is called. */
export function helpPath({ where }: Pick<DeliveryReason, "where">, d?: Pick<Delivery, "to" | "has_account">): { label: string; path: string } | null {
  if (where === "email") return { label: "Open email settings", path: "/admin/settings/email" };
  if (where === "channels") return { label: "View channels", path: "/admin/settings/channels" };
  if (where === "person" && d?.to && d.has_account) return { label: "View person", path: userPage(d.to) };
  return null;
}

const at = (path: string) => (id: string) => `${path}/${encodeURIComponent(id)}`;

const ABOUT: Record<string, (id: string) => string> = {
  asset: at("/admin/assets"),
  collection: at("/admin/collections"),
  prompt: at("/prompts"),
  resource: at("/admin/resources"),
  site: at("/sites"),
  knowledge_page: at("/knowledge/pages"),
  project: at("/projects"),
  automation: at("/admin/automations"),
  approval: at("/approvals"),
  // Its id is the kind and the name.
  connection: (id) => `/admin/connections/${id.split("/").map(encodeURIComponent).join("/")}`,
};

/** The page of what a message is about. Nothing for one that is gone, or that has no page. */
export const aboutPath = (about: DeliveryPage["about"]): string | undefined => (about && !about.gone ? ABOUT[about.kind]?.(about.id) : undefined);
