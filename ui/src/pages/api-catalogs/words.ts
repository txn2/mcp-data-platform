import type { ApiDescription, Catalog, CatalogConnection, CatalogState, DescriptionFormat } from "@/api/admin/hooks/apiCatalogs";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

export const PAGE = "/admin/api-catalogs";
export const CATALOG_PARTS = ["descriptions", "knowledge"] as const;
export const pageOf = (id: string, part = "") => `${PAGE}/${encodeURIComponent(id)}${part && `/${part}`}`;
export const operationsPage = (id: string) => `/admin/apis?catalog=${encodeURIComponent(id)}`;
export const descriptionPage = (id: string, name: string) => pageOf(id, `descriptions/${encodeURIComponent(name)}`);

/** How a catalog or a description stands, what needs work first, and what that means. */
export const STATES: Record<CatalogState, { word: string; tone: Tone; says?: string }> = {
  search_failed: { word: "Search is not ready", tone: "bad", says: "People and assistants find its operations only by exact words" },
  change_waits: { word: "A change waits", tone: "warn", says: "Decide whether connections use the new description" },
  not_checked: { word: "Not checked", tone: "warn", says: "The last look for changes failed" },
  no_description: { word: "No API description", tone: "off", says: "Add its description" },
  no_operations: { word: "No operations", tone: "warn", says: "Replace its description with a complete one" },
  search_waiting: { word: "Waiting for the search", tone: "wait", says: "It starts in a few minutes" },
  search_preparing: { word: "Preparing the search", tone: "go", says: "It takes a few minutes" },
  ready: { word: "Ready", tone: "ok" },
};
export const STATE_ORDER = Object.keys(STATES);

export const FORMATS: Record<DescriptionFormat, string> = { openapi: "OpenAPI", swagger: "Swagger 2.0", wsdl: "WSDL", graphql: "GraphQL" };
export const SOURCES: Record<ApiDescription["source"], string> = { url: "From a web address", file: "From a file", text: "Pasted", portal: "Built in" };

export const inQuotes = (text: string) => `“${text.length > 60 ? `${text.slice(0, 59)}…` : text}”`;
export const fullName = ({ name, version }: Pick<Catalog, "name" | "version">) => (version ? `${name}, version ${version}` : name);
export const connectionId = ({ kind, name }: CatalogConnection) => `${kind}/${name}`;
export const connectionPage = ({ kind, name }: CatalogConnection) => `/admin/connections/${encodeURIComponent(kind)}/${encodeURIComponent(name)}`;

/** "shop, till and web-store", or the first three and how many others. */
export function sayNames(names: string[], [one, many]: [string, string] = ["other", "others"]): string {
  if (names.length > 3) return `${names.slice(0, 3).join(", ")} and ${plural(names.length - 3, one, many)}`;
  if (names.length < 2) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export const uses = (n: number) => (n === 1 ? "uses" : "use");

const DAY = 86_400;
/** How often the portal looks: what can be chosen, in seconds. */
export const EVERY: { value: string; label: string }[] = [
  { value: "0", label: "Never" },
  { value: String(DAY), label: "Every day" },
  { value: String(7 * DAY), label: "Every week" },
  { value: String(30 * DAY), label: "Every month" },
];

const HOUR = 3_600;
/** "Every week", or "Every 36 hours" for a time that was set another way. */
export function sayEvery(seconds: number): string {
  const known = EVERY.find((e) => e.value === String(seconds));
  if (known) return known.label;
  return seconds % DAY === 0 ? `Every ${plural(seconds / DAY, "day")}` : `Every ${plural(Math.round(seconds / HOUR), "hour")}`;
}
/** The choices, with the one that is saved among them. */
export const everyChoices = (seconds: number) => (EVERY.some((e) => e.value === String(seconds)) ? EVERY : [...EVERY, { value: String(seconds), label: sayEvery(seconds) }]);

/** When the portal looks next, from now: "tomorrow". The hour depends on what else it does. */
export function sayNext(at: string, now = Date.now()): string {
  const hours = (new Date(at).getTime() - now) / 3_600_000;
  if (hours <= 0.25) return "in a few minutes";
  const days = Math.round((new Date(at).setHours(0, 0, 0, 0) - new Date(now).setHours(0, 0, 0, 0)) / 86_400_000);
  if (days < 2) return days === 0 ? "today" : "tomorrow";
  return `in ${plural(days, "day")}`;
}

const ADDRESS = /^https:\/\/[^\s/]+\.[^\s]+$/;
export const checkAddress = (address: string) => (ADDRESS.test(address.trim()) ? "" : "Type a full address that starts with https://.");
