import type { StorageReport, StorageSpool, StorageUnread, StoreView } from "@/api/admin/types";
import { sayDate, sayMonthOf } from "@/lib/values";

// The places where the platform stores data, as an administrator reads them.

export type Level = "critical" | "warning" | "unread" | "";

export interface Place {
  /** The key its history is kept under. */
  store: string;
  name: string;
  about: string;
  used: number;
  total: number | null;
  percent: number | null;
  level: Level;
  /**
   * Where its limit comes from: one that was entered, a budget, the disk
   * itself, or for a bucket without a budget the disks it shares.
   */
  from: "limit" | "budget" | "disk" | "shared";
  growth7: number | null;
  growth30: number | null;
  /** When it is full, by the growth of 7 and of 30 days, the earlier first. */
  full: Date[];
  /** How long it is measured, and how long it has to be to know its growth, in hours. */
  measured: number;
  needed: number;
  spool?: StorageSpool;
  unread?: StorageUnread;
}

const PURPOSES: Record<string, string> = {
  portal_assets: "Assets", thumbnails: "Previews", resources: "Resources", script_outputs: "Files made by automations",
  exports: "Exports", webhooks: "Webhooks", maps: "Maps", sites: "Sites",
};
export const sayPurpose = (purpose: string): string => PURPOSES[purpose] ?? "Other files";

const nameIn = (store: string) => store.slice(store.indexOf(":") + 1);

function sayPlace(store: string, kind: StoreView["kind"], report: StorageReport): Pick<Place, "name" | "about"> {
  if (kind === "database") return { name: "Database", about: "Settings, texts, the record of events and what search needs" };
  if (kind === "seaweedfs") {
    const servers = report.seaweedfs?.capacity.servers ?? 0;
    return { name: "Disks of the file storage", about: servers > 0 ? `SeaweedFS, ${servers} ${servers === 1 ? "server" : "servers"}` : "SeaweedFS" };
  }
  const name = nameIn(store);
  if (kind === "spool") {
    const dir = report.spools.find((s) => s.replica === name)?.dir;
    return { name: `Disk of the webhook buffer on ${name}`, about: `Webhooks wait${dir ? ` in ${dir}` : ""} until they are stored` };
  }
  const purposes = report.buckets.filter((b) => b.bucket === name).map((b) => sayPurpose(b.purpose));
  return { name: `Bucket ${name}`, about: purposes.map((p, i) => (i === 0 ? p : p.charAt(0).toLowerCase() + p.slice(1))).join(", ") };
}

function limitOf({ kind, capacity_from }: StoreView): Place["from"] {
  if (kind === "database") return "limit";
  if (kind !== "bucket") return "disk";
  return capacity_from === "seaweedfs" ? "shared" : "budget";
}

function placeOf(s: StoreView, report: StorageReport): Place {
  return {
    ...sayPlace(s.store, s.kind, report),
    store: s.store,
    used: s.used_bytes,
    total: s.total_bytes,
    percent: s.percent_used,
    level: s.level ?? "",
    from: limitOf(s),
    growth7: s.rate_7d_bytes_per_day,
    growth30: s.rate_30d_bytes_per_day,
    full: [s.full_at_7d, s.full_at_30d].filter((at) => at !== null).map((at) => new Date(at)).sort((a, b) => a.getTime() - b.getTime()),
    measured: s.history_hours,
    needed: s.rate_7d_min_history_hours,
    spool: report.spools.find((sp) => s.store === `spool:${sp.replica}`),
  };
}

const lastRead = (u: StorageUnread, report: StorageReport): Place => ({
  ...sayPlace(u.store, u.kind, report),
  store: u.store, used: u.used_bytes, total: u.total_bytes, percent: null, level: "unread", from: "disk", growth7: null, growth30: null, full: [], measured: 0, needed: 0, unread: u,
});

const ORDER: Level[] = ["critical", "warning", "unread", ""];

/** Every place, what needs attention first. */
export function placesOf(report: StorageReport): Place[] {
  const silent = new Set(report.unread.map((u) => u.store));
  const all = [...report.stores.filter((s) => !silent.has(s.store)).map((s) => placeOf(s, report)), ...report.unread.map((u) => lastRead(u, report))];
  return all.sort((a, b) => ORDER.indexOf(a.level) - ORDER.indexOf(b.level));
}

/** What needs attention first: the worst, and of those the one that is full first. */
export function worstOf(places: Place[]): Place[] {
  const soon = (p: Place) => p.full[0]?.getTime() ?? Infinity;
  return places.filter((p) => p.level === "critical" || p.level === "warning").sort((a, b) => ORDER.indexOf(a.level) - ORDER.indexOf(b.level) || soon(a) - soon(b));
}

/** Nobody knows how much fits, and it can be told. */
export const hasNoLimit = (p: Place) => p.total === null && p.from !== "shared" && p.level !== "unread";
/** Measured for too short a time to know how fast it grows. */
export const isNew = (p: Place) => p.growth7 === null && p.growth30 === null && p.measured < p.needed;

const DAY = 86_400_000;
const FAR = 330;
const TOO_FAR = 3 * 365;

const days = (at: Date, now: number) => (at.getTime() - now) / DAY;

/** Two days, or one where both are the same: "between January 19 and January 29". */
function sayBetween(first: Date, last: Date, now: number): string {
  const [soon, late] = [days(first, now), days(last, now)];
  const say = (at: Date) => (days(at, now) > FAR ? sayMonthOf(at) : sayDate(at, new Date(now)));
  const [a, b] = [say(first), say(last)];
  if (a === b || late - soon < 1) return `${soon > FAR ? "in" : "around"} ${a}`;
  return late > TOO_FAR ? `after ${a}` : `between ${a} and ${b}`;
}

/** When it is full, or "" when there is no day. */
export function sayFull({ full }: Pick<Place, "full">, now = Date.now()): string {
  const [first, last = first] = full;
  if (!first || !last) return "";
  const soon = days(first, now);
  if (soon <= 0) return "now";
  return soon > TOO_FAR ? "in more than 3 years" : sayBetween(first, last, now);
}

const ENTRY_PAGES: Partial<Record<string, string>> = { asset: "/admin/assets/", resource: "/admin/resources/", collection: "/admin/collections/", automation: "/admin/automations/", site: "/sites/", table: "/scratch-tables/" };
/** Where an entry is opened. A map has no page. */
export const entryPage = (kind: string, id: string): string => (ENTRY_PAGES[kind] ? `${ENTRY_PAGES[kind]}${encodeURIComponent(id)}` : "");
