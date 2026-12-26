import type { Channel, ChannelInput, ChannelKind } from "@/api/admin/hooks/channels";
import { plural } from "@/lib/values";
import { DAY, HOUR, MINUTE } from "../section/say";

// A channel as its form holds it, and how one is told (#3505).

export interface ChannelFacts {
  channels: ChannelState[];
  /** People who turned these emails off. */
  email_off: string[];
}

export interface ChannelState {
  name: string;
  last_delivered_at?: string;
  sent_last_hour: number;
  waiting: number;
  held_back: number;
  not_delivered?: { at: string; reason: string };
  used_by: { kind: string; id: string; name?: string }[];
}

export interface ChannelForm {
  name: string;
  description: string;
  kind: ChannelKind;
  connection: string | null;
  target: string;
  format: "text" | "json";
  recipients: string[];
  /** Every address always gets it, whatever it chose. */
  always: boolean;
  reply_to: string | null;
  daily: boolean;
  /** In seconds. Null is the platform's own time. */
  repeat_after: number | null;
  max_per_hour: number | null;
}

const UNIT: Record<string, number> = { h: HOUR, m: MINUTE, s: 1, ms: 0.001 };

/** Reads how Go writes a length of time: "1h30m0s". */
export const readGoTime = (text: string | undefined): number => [...(text ?? "").matchAll(/([\d.]+)(ms|h|m|s)/g)].reduce((sum, [, n, unit]) => sum + Number(n) * UNIT[unit!]!, 0);

export const MOST_HELD = 30 * DAY;

export const NEW_CHANNEL: ChannelForm = { name: "", description: "", kind: "slack", connection: null, target: "", format: "text", recipients: [], always: false, reply_to: null, daily: false, repeat_after: HOUR, max_per_hour: 60 };

/** Each value, and an empty one where the server left it out. */
const given = (c: Channel) => ({ description: "", target: "", recipients: [], ...c });

export function formOf(channel: Channel): ChannelForm {
  const c = given(channel);
  return {
    name: c.name,
    description: c.description,
    kind: c.kind,
    connection: c.connection || null,
    target: c.target,
    format: c.format === "json" ? "json" : "text",
    recipients: c.recipients.map((r) => r.toLowerCase()),
    always: Boolean(c.delivery_list),
    reply_to: c.reply_to || null,
    daily: c.mode === "daily",
    repeat_after: readGoTime(c.repeat_after) || null,
    max_per_hour: c.max_per_hour || null,
  };
}

export const isChat = (kind: ChannelKind) => kind === "slack" || kind === "mattermost";

/** Only what its kind has: the server refuses what is left of another one. */
export function inputOf(f: ChannelForm, enabled: boolean): ChannelInput {
  const own = {
    slack: { connection: f.connection ?? "", target: f.target.trim() },
    mattermost: { connection: f.connection ?? "", target: f.target.trim() },
    webhook: { connection: f.connection ?? "", format: f.format },
    email: { recipients: f.recipients, delivery_list: f.always, reply_to: f.reply_to ?? "" },
  }[f.kind];
  return { kind: f.kind, description: f.description.trim(), enabled, mode: f.daily ? "daily" : "immediate", repeat_after: `${f.repeat_after ?? 0}s`, max_per_hour: f.max_per_hour ?? 0, ...own };
}

/** "Store ops" becomes "store-ops": automations write the name. */
export const tidyName = (text: string) => text.trim().toLowerCase().replace(/^#/, "").replace(/[\s_]+/g, "-");

export function nameProblem(text: string, taken: string[]): string {
  const name = tidyName(text);
  if (!/^[a-z0-9][a-z0-9-]*$/.test(name)) return "The name can have small letters, numbers and dashes, and starts with a letter or number.";
  return taken.includes(name) ? "There is a channel with this name already." : "";
}

/** A chat service names a channel by an identifier, which says nothing to a reader. */
const isId = (target: string) => /^[A-Z0-9]{8,}$/.test(target) || /^[a-z0-9]{26}$/.test(target);

export function sayGoesTo(c: Channel): string {
  if (c.kind === "email") return `${plural(c.recipients?.length ?? 0, "address", "addresses")}${c.delivery_list ? ", always all" : ""}`;
  if (c.kind === "webhook") return `Connection ${c.connection}`;
  const where = !c.target ? "People choose the channel when they share" : isId(c.target) ? "One channel there" : `#${c.target}`;
  return `${where}, connection ${c.connection}`;
}

const WHY: [RegExp, string][] = [
  [/not_in_channel/, "The bot is not in the channel. Invite it there, and send a test."],
  [/channel_not_found|is_archived/, "The channel does not exist there any more. Edit this channel and choose another one."],
  [/invalid_auth|token_revoked|token_expired|HTTP 401/, "The service does not accept the token of the connection any more. Renew it there, and send a test."],
];
const LONGEST = 140;

/** Why a post did not arrive, and what to do where that is known. */
export function sayNotDelivered(reason: string): string {
  const known = WHY.find(([when]) => when.test(reason));
  return known ? known[1] : `The service answered: ${reason.length > LONGEST ? `${reason.slice(0, LONGEST)}…` : reason}`;
}

/** Its connection was deleted: nothing can be delivered. */
export const lostConnection = (c: Channel) => Boolean(c.warnings?.length);

export type Standing = "off" | "failed" | "new" | "works";
export const standingOf = (c: Channel, state: ChannelState | undefined): Standing => {
  if (!c.enabled) return "off";
  if (lostConnection(c) || state?.not_delivered) return "failed";
  return state?.last_delivered_at ? "works" : "new";
};

const KIND_OF_USE: Record<string, string> = { script: "Automation ", endpoint: "Endpoint ", site: "Site ", application: "Application " };
export const sayUse = (u: ChannelState["used_by"][number]) => `${KIND_OF_USE[u.kind] ?? ""}${u.name || u.id}`;
