import type { Delivery, DeliveryPage, DeliveryReason, DeliveryStatus } from "@/api/admin/hooks/deliveries";
import type { Tone } from "@/lib/status";
import { sayDateAndHour } from "@/lib/values";
import { userPage } from "@/lib/peopleWords";

// What the Delivery history calls things.

export const STATUS: Record<DeliveryStatus, { word: string; tone: Tone; help: string }> = {
  failed: { word: "Failed", tone: "bad", help: "It was not sent, and nothing more is tried" },
  pending: { word: "Waiting", tone: "wait", help: "It is sent at its time or at the next try" },
  sending: { word: "Sending", tone: "go", help: "It is on its way to the mail server or to the service of the channel" },
  sent: { word: "Sent", tone: "ok", help: "The mail server, or the service of the channel, took it" },
};

export const KINDS: Record<string, string> = {
  share: "Someone shared something",
  comment: "Comments and answers",
  mention: "Someone was named in a comment",
  approval: "A decision is needed, or was made",
  alert: "Storage, webhooks, databases and changed APIs",
  script_run: "A scheduled run failed",
  connection_auth: "Someone has to sign in again",
  verification: "A “Verified” mark is about to end",
  channel: "Sent to a channel by an automation or a person",
  message: "Sent by one person to another",
  review_queue: "Insights wait to be reviewed",
  account: "How someone signs in was changed. Always sent",
};

const NTH = ["first", "second", "third", "fourth", "fifth"];
const nth = (n: number) => NTH[n - 1] ?? `${n}th`;
const upper = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

function sayWaiting({ digest, tries, next_at: next }: Delivery, mail: "ready" | "off" | "none", channel: boolean): string {
  if (mail !== "ready" && !channel) return "Waits for a mail server";
  const when = next ? sayDateAndHour(new Date(next)) : "soon";
  if (digest) return `In the summary: ${when}`;
  return `${upper(nth(tries + 1))} try: ${when}`;
}

/** What happened to a message, in a few words. */
export function sayWhat(d: Delivery, mail: "ready" | "off" | "none"): string {
  if (d.status === "failed") return d.reason_name || "Not recorded";
  if (d.status === "sending") return "Being sent now";
  if (d.status === "pending") return sayWaiting(d, mail, !d.to);
  if (d.tries > 1) return `On the ${nth(d.tries)} try`;
  return d.digest ? "In a daily summary" : "On the first try";
}

/** Where a failure is repaired, and what that is called. */
export function helpPath({ where }: Pick<DeliveryReason, "where">, d?: Pick<Delivery, "to" | "has_account">): { label: string; path: string } | null {
  if (where === "email") return { label: "Open the email settings", path: "/admin/settings/email" };
  if (where === "channels") return { label: "See the channels", path: "/admin/settings/channels" };
  if (where === "person" && d?.to && d.has_account) return { label: "See the person", path: userPage(d.to) };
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
  automation: at("/admin/automations"),
  approval: at("/approvals"),
  // Its id is the kind and the name.
  connection: (id) => `/admin/connections/${id.split("/").map(encodeURIComponent).join("/")}`,
};

/** The page of what a message is about. Nothing for one that is gone, or that has no page. */
export const aboutPath = (about: DeliveryPage["about"]): string | undefined => (about && !about.gone ? ABOUT[about.kind]?.(about.id) : undefined);
