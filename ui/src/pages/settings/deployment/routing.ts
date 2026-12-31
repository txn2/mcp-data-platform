import type { Candidate, Integration, IntegrationItem } from "@/api/admin/hooks/integrations";
import { finds } from "@/lib/picker";
import type { Tone } from "@/lib/status";
import { compareNames } from "@/lib/sortByName";
import { sayCount } from "@/lib/values";
import { HOUR, MINUTE, sayTime } from "../section/say";

// Which automation tells the network about each web address (#3522).

export const JOB = "site_routing";
export const USUAL_SECONDS = 15 * MINUTE;
export const LEAST_SECONDS = MINUTE;
export const MOST_SECONDS = 24 * HOUR;

export const EXAMPLE = `INTEGRATION = "site_routing"

def route(req):
    # req["hosts"] has every address, req["added"] and req["removed"] the changes
    return {h["hostname"]: {"status": "ready", "message": "routed"} for h in req["hosts"]}`;

/** "every 15 minutes", "every hour" */
export const sayEvery = (seconds: number): string => (seconds === MINUTE ? "every minute" : seconds === HOUR ? "every hour" : `every ${sayTime(seconds)}`);

export type Standing = "none" | "cannot" | "running" | "new" | "failed" | "works";

export function standingOf(i: Integration | undefined): Standing {
  if (!i?.binding) return "none";
  const { current_run_id, retry_requested, last_status } = i.binding;
  if (current_run_id || retry_requested) return "running";
  if (!i.running_version) return "cannot";
  if (!last_status) return "new";
  return last_status === "succeeded" ? "works" : "failed";
}

export const STANDING: Record<Exclude<Standing, "none">, { word: string; tone: Tone }> = {
  cannot: { word: "Cannot run", tone: "bad" },
  running: { word: "Running", tone: "go" },
  new: { word: "Not run yet", tone: "wait" },
  failed: { word: "Last run failed", tone: "bad" },
  works: { word: "Working", tone: "ok" },
};

/** The newest version has to be approved before it can run. */
export const needsApproval = (c: Candidate | undefined): boolean => c !== undefined && !(c.running_serves && c.running_version === c.version);

const text = (v: unknown) => (typeof v === "string" ? v : "");

/** What an address belongs to: "Site shop, environment dev", "Application store-visits". */
export function sayFor({ entry: e }: Pick<IntegrationItem, "entry">): string {
  if (text(e.application)) return `Application ${text(e.application)}${e.kind === "domain" ? ", custom domain" : ""}`;
  const environment = text(e.environment) && `, environment ${text(e.environment)}`;
  const role = e.kind !== "domain" ? "" : e.primary ? ", main address" : text(e.redirects_to) ? `, redirects to ${text(e.redirects_to)}` : ", custom domain";
  return `Site ${text(e.site)}${environment}${role}`;
}

const ORDER = { failed: 0, pending: 1, ready: 2 };
const rank = (i: IntegrationItem) => (i.overdue ? 0 : ORDER[i.status]);

/** Those that fit what is typed, the ones with a problem first. */
export const addressesFound = (items: IntegrationItem[], typed: string, onlyFailed: boolean): IntegrationItem[] =>
  items
    .filter((i) => (!onlyFailed || i.status === "failed") && (!typed.trim() || finds({ id: i.key, name: i.key, words: sayFor(i) }, typed)))
    .sort((a, b) => rank(a) - rank(b) || compareNames(a.key, b.key));

/** "4 ready, 1 waiting, 1 failed" */
export function sayStates(items: IntegrationItem[]): string {
  const count = (s: IntegrationItem["status"]) => items.filter((i) => i.status === s).length;
  const all = [[count("ready"), "ready"], [count("pending"), "waiting"], [count("failed"), "failed"]] as const;
  return all.filter(([n]) => n > 0).map(([n, word]) => `${sayCount(n)} ${word}`).join(", ");
}
