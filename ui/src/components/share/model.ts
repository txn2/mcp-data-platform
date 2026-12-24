import type { RemovedShare, Share, SharePermission } from "@/api/portal/types";
import type { AccessRole } from "@/lib/access";
import { homeZone, momentOf } from "@/lib/fieldTime";
import { compareOrdinal } from "@/lib/sortByName";
import { plural } from "@/lib/values";

/**
 * The share dialog's reading of an item's shares (#2291): who has access, the
 * one general link, the links older than it, and the posts to channels. Pure,
 * so the dialog's rules are tested without rendering it.
 */

/** GeneralMode is who can open an item without being added: nobody, anyone who signs in, anyone. */
export type GeneralMode = "none" | "authenticated" | "public";

/** named reports whether a share is addressed to a person or a group. */
export function named(s: Share): boolean {
  return Boolean(s.shared_with_user_id || s.shared_with_email || s.shared_with_persona);
}

/** posted reports whether a share is the link a post to a channel created. */
export function posted(s: Share): boolean {
  return s.origin === "channel_post" || Boolean(s.posted_to);
}

/** live reports whether a share is in force at now. */
export function live(s: Share, now: number): boolean {
  return !s.revoked && (!s.expires_at || new Date(s.expires_at).getTime() > now);
}

/**
 * isGeneralLink is the server's rule (portaldomain.IsGeneralLink): a link
 * addressed to nobody, not made by a post, still in force.
 */
export function isGeneralLink(s: Share, now: number): boolean {
  return live(s, now) && !named(s) && !posted(s);
}

/** The shares an item's dialog lists, in the groups it lists them under. */
export interface ShareGroups {
  /** People and groups, oldest grant first. */
  grants: Share[];
  /** The newest general link, which General access reads and changes. */
  link: Share | undefined;
  /** The newest one that has ended, while no general link is in force. */
  ended: Share | undefined;
  /** General links older than it, from before an item had one. */
  otherLinks: Share[];
  /** Links posts to channels made, newest first. */
  posts: Share[];
}

/** groupShares sorts an item's shares into what the dialog shows. */
export function groupShares(shares: Share[], now: number): ShareGroups {
  const active = shares.filter((s) => live(s, now));
  const byCreated = (a: Share, b: Share) => compareOrdinal(a.created_at, b.created_at);
  const links = active.filter((s) => isGeneralLink(s, now)).sort(byCreated);
  const ended = shares.filter((s) => !s.revoked && !live(s, now) && !named(s) && !posted(s)).sort(byCreated);
  return {
    grants: onePerRecipient(active.filter(named).sort(byCreated)),
    link: links[links.length - 1],
    ended: links.length ? undefined : ended[ended.length - 1],
    otherLinks: links.slice(0, -1).reverse(),
    posts: active.filter((s) => !named(s) && posted(s)).sort((a, b) => byCreated(b, a)),
  };
}

/** recipientKey is who a grant names, as the dialog tells recipients apart. */
export function recipientKey(s: Share): string {
  return s.shared_with_persona ? `g:${s.shared_with_persona}` : `p:${recipientOf(s).toLowerCase()}`;
}

/**
 * onePerRecipient is one grant for each person or group: the one that lets
 * them do most, where older versions made several (#2947).
 */
function onePerRecipient(grants: Share[]): Share[] {
  const by = new Map<string, Share>();
  for (const g of grants) {
    const held = by.get(recipientKey(g));
    if (!held || (held.permission === "viewer" && g.permission === "editor")) by.set(recipientKey(g), g);
  }
  return [...by.values()];
}

/** removedText is the toast after access was removed, saying what still lets them in (#2947). */
export function removedText(name: string, left: RemovedShare | undefined): string {
  if (left?.unchecked) return `Removed ${name}. Whether they can still open this could not be checked.`;
  const still = left?.still_opens ?? [];
  if (still.length === 0) return `Removed ${name}`;
  if (still.length === 1 && still[0]!.startsWith("through ")) return `Removed ${name}. They can still open this ${still[0]}.`;
  return `Removed ${name}. They can still open this: ${still.join("; ")}.`;
}

/** generalMode is the mode General access reads. */
export function generalMode(link: Share | undefined): GeneralMode {
  if (!link) return "none";
  return link.access_mode === "public" ? "public" : "authenticated";
}

/** The three modes, as General access names and explains them. */
export const MODES: Record<GeneralMode, { label: string; sentence: string }> = {
  none: { label: "Only people added", sentence: "Only the people and personas above can open it." },
  authenticated: { label: "Anyone who can sign in", sentence: "Anyone with an account here can open it if they have the link." },
  public: { label: "Anyone with the link", sentence: "No sign-in. Anyone the link is forwarded to can open it." },
};

const RANK: Record<GeneralMode, number> = { none: 0, authenticated: 1, public: 2 };

/** wider is the posted and older links that let in more people than General access says. */
export function wider({ posts, otherLinks }: Pick<ShareGroups, "posts" | "otherLinks">, mode: GeneralMode): { public: number; authenticated: number } {
  const over = [...posts, ...otherLinks].map(generalMode).filter((m) => RANK[m] > RANK[mode]);
  return { public: over.filter((m) => m === "public").length, authenticated: over.filter((m) => m === "authenticated").length };
}

/** linkSentence is what General access says under its mode. */
export function linkSentence(mode: GeneralMode, { ended, others, alone }: { ended: boolean; others: boolean; alone: boolean }): string {
  if (ended) {
    const who = alone ? "Only you can open this." : "Only the people and personas above can open this.";
    return `The link has stopped working. ${others ? "The people and personas above can still open this, and so can people with the links below." : who}`;
  }
  return mode === "none" && others ? "Copy link works only for the people and personas above." : MODES[mode].sentence;
}

/** whoOpens is who the link that Copy link copies works for, and must never say too few. */
export function whoOpens(mode: GeneralMode, { alone, general }: { alone: boolean; general: boolean }): string {
  if (mode === "public") return "Anyone who gets this link can open it, without signing in.";
  if (mode === "authenticated") return "Anyone with an account here can open this link.";
  if (!alone) return "Only the people and personas above can open this link.";
  return `Only you can open this link. Add someone first${general ? ", or change general access" : ""}.`;
}

/** How long a link anyone can open may work, as the server reads it. */
export const LIFETIMES = [
  { value: "1h", label: "In 1 hour", hours: 1 },
  { value: "24h", label: "In 24 hours", hours: 24 },
  { value: "168h", label: "In 7 days", hours: 168 },
  { value: "720h", label: "In 30 days", hours: 720 },
] as const;

/** When a link stops working: after one of the lifetimes, or at a date of its own. */
export interface LinkEnd {
  after: (typeof LIFETIMES)[number]["value"] | "date";
  /** The wall time where the reader is, as a date input holds it. */
  date: string;
}

/** endOf is the moment a choice comes to, or null while no date is chosen. */
export function endOf(end: LinkEnd, now: number): Date | null {
  if (end.after === "date") return momentOf(end.date, homeZone())?.at ?? null;
  return new Date(now + LIFETIMES.find((l) => l.value === end.after)!.hours * 3_600_000);
}

/** expiresIn is a choice as the server takes it: a length of time from now. */
export function expiresIn(end: LinkEnd, now: number): string {
  if (end.after !== "date") return end.after;
  const at = endOf(end, now)?.getTime() ?? now;
  return `${Math.max(1, Math.round((at - now) / 1000))}s`;
}

/** The lifetime a link starts with. */
export const DEFAULT_LIFETIME = "24h";

/** The most a banner may hold, as the server allows it. */
export const MAX_BANNER = 500;

/** A notice an owner can take instead of writing one. */
export const STOCK_NOTICE = "Proprietary and confidential. Only share with people allowed to see it.";

/** The most a note to recipients may hold, as the server allows it. */
export const MAX_MESSAGE = 500;

/** What a person or persona can be given, and what each lets them do. */
export const SHARE_ROLES: AccessRole[] = [
  { value: "viewer", label: "Can view", help: "Open it, save a copy and leave feedback." },
  { value: "editor", label: "Can edit", help: "Also change it and save new versions." },
];

/** roleLabel names a permission by what the person can do. */
export function roleLabel(p: SharePermission): string {
  return p === "editor" ? "Can edit" : "Can view";
}

/** recipientOf is who a grant names: the group, or the address or id. */
export function recipientOf(s: Share): string {
  return s.shared_with_persona || s.shared_with_email || s.shared_with_user_id || "";
}

/** opened is how many times a link was opened. */
export const opened = (n: number): string => (n > 0 ? `opened ${plural(n, "time")}` : "not opened yet");

/**
 * accessEnds is the countdown a grant made before #2291 may still carry:
 * "Access ends in 3 days". A grant with no end says nothing.
 */
export function accessEnds(expiresAt: string | undefined, now: number): string {
  if (!expiresAt) return "";
  const ms = new Date(expiresAt).getTime() - now;
  if (ms <= 0) return "Access has ended";
  const hours = Math.floor(ms / 3_600_000);
  if (hours < 1) return "Access ends within the hour";
  if (hours < 24) return `Access ends in ${hours} ${hours === 1 ? "hour" : "hours"}`;
  const days = Math.floor(hours / 24);
  return `Access ends in ${days} ${days === 1 ? "day" : "days"}`;
}

/** sharedWith is the toast after a share: "Shared with Ann" or "Shared with Ann and 2 others". */
export function sharedWith(names: string[]): string {
  if (names.length === 0) return "";
  const [first, ...rest] = names;
  if (rest.length === 0) return `Shared with ${first}`;
  return `Shared with ${first} and ${rest.length} ${rest.length === 1 ? "other" : "others"}`;
}

/**
 * MAX_EMAILED is how many people one share emails at most (#2906): past it
 * the rest are told in their Inbox only. It is pkg/notification's maxFanout,
 * and model.test.ts holds the two together.
 */
export const MAX_EMAILED = 200;

/** The most people and personas added at a time. A persona is the way to reach more. */
export const MAX_AT_ONCE = 50;

/** tooMany is what the dialog says past that, or "". */
export const tooMany = (n: number): string =>
  n > MAX_AT_ONCE ? `You can add ${MAX_AT_ONCE} at a time. Take ${n - MAX_AT_ONCE} off the list, or add a persona.` : "";

/** Whom a share reaches, as "Tell them" counts it: the people in it, and how many of them are guests. */
export interface Reach {
  people: number;
  guests: number;
}

/**
 * tellThem says who a share tells and how (#2906): everyone it reaches gets
 * an Inbox row, and email by their own settings, at most MAX_EMAILED people.
 * A guest has no Inbox, and only the email carries a link they can open.
 */
export function tellThem({ people, guests }: Reach, tell: boolean): string {
  if (!tell) return guests > 0 ? "Nobody is told. A guest needs the email: the link to open this is in it." : "They are not told. They find it under Shared with me.";
  if (guests > 0 && guests === people) return "They get an email. Guests have no Inbox here.";
  if (people > MAX_EMAILED) return `Up to ${plural(people, "person", "people")} get it in their Inbox. Email goes to the first ${MAX_EMAILED}, if they have email turned on.`;
  return "They will be notified in their Inbox, and by email if they have email turned on.";
}

/** guestNote is what adding an address with no account comes to. */
export function guestNote(guests: string[], isFile: boolean, othersEdit = false): string {
  const who = guests.length === 1 ? `${guests[0]} has no account here.` : `${guests.length} of these addresses have no account here.`;
  const gets = isFile ? "They get an email, and can open this once they have an account." : "They get an email with a link, and can only view.";
  return `${who} ${gets}${othersEdit ? " Everyone else on the list can edit." : ""}`;
}

/** pageLink is what Copy link copies with no general link: the item's own page. */
export function pageLink(origin: string, type: "asset" | "collection" | "prompt" | "resource", id: string): string {
  const section = { asset: "assets", collection: "collections", prompt: "prompts", resource: "resources" }[type];
  return `${origin}/portal/${section}/${id}`;
}

/** linkURL is what a general link opens at. */
export function linkURL(origin: string, s: Share): string {
  return `${origin}/portal/view/${s.token}`;
}
