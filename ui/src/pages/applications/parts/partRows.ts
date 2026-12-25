import type { ApplicationDetail, Part, PartKind, SitePart } from "@/api/applications/types";
import { saySchedule } from "@/pages/automations/words";
import { plural } from "@/lib/values";
import { sayRange } from "../interfaceVersion";
import { KINDS, siteName } from "../words";

// What each part of an application is called, says of itself, and how its
// version stands beside the last release (#3373).

export const ORDER: PartKind[] = ["script", "source", "site", "schema", "asset"];
export const GROUP: Record<PartKind, string> = { script: "Automations", source: "Webhook sources", site: "Sites", schema: "Database tables", asset: "Assets" };

/** A part with what the application knows of it. */
export interface PartRow {
  part: Part;
  name: string;
  under: string;
  paused: boolean;
  /** Set when its newest version is not in the last release. */
  change?: { from: number; to: number };
  site?: SitePart;
  /** The environment its site calls, which the application does not have. */
  missing?: string;
}

const an = (word: string) => (/^[aeiou]/.test(word) ? "An" : "A");

function nameOf({ kind, id, state, name }: Part): string {
  const word = KINDS[kind].one;
  if (state === "closed") return `${an(word)} ${word} that you cannot open`;
  if (state === "deleted") return name || `${an(word)} ${word} that was deleted`;
  return kind === "site" ? siteName(id) : name || word;
}

/** When an automation runs: its events, its schedules, or only when asked. */
function sayWhen({ event_sources, schedules, description }: Part): string {
  const runs = [
    ...(event_sources ?? []).map((s) => `At each webhook event of “${s}”`),
    ...(schedules ?? []).filter((s) => s.enabled).map((s) => saySchedule(s)),
  ];
  return [description, ...runs].filter(Boolean).join(". ");
}

function saySite(site: SitePart | undefined, contract: number | undefined, id: string): string {
  const environment = `Uses ${id.split("/")[1] ?? "no environment"}`;
  if (!site) return environment;
  if (!site.contract) return `${environment}. The site does not state an interface version`;
  return site.compatible ? `${environment}. Works with interface version ${sayRange(site.contract)}` : `${environment}. The site works with interface version ${sayRange(site.contract)}, and the application has ${contract ?? 0}`;
}

const saySource = ({ requests_last_day: n, description = "" }: Part) => (n === undefined ? description : `${plural(n, "request")} in the last day`);
const saySchema = (schema: ApplicationDetail["schema"]) => (schema ? `In ${schema.connection}, ${schema.migration_version ? `migration ${schema.migration_version} applied` : "no migration applied yet"}` : "");

function sayUnder(part: Part, { application, schema }: ApplicationDetail, site?: SitePart): string {
  if (part.state === "deleted") return "Somebody deleted this part. Remove it from the application.";
  if (part.state === "closed") return "Ask its owner for access.";
  switch (part.kind) {
    case "script": return sayWhen(part);
    case "source": return saySource(part);
    case "site": return saySite(site, application.contract_version, part.id);
    case "schema": return saySchema(schema);
    default: return part.description ?? "";
  }
}

export function rowsOf(detail: ApplicationDetail): PartRow[] {
  const pending = new Map((detail.pending ?? []).map((p) => [`${p.kind}:${p.part_id}`, p]));
  const names = new Set(detail.application.environments.map((e) => e.name));
  return detail.parts.map((part) => {
    const site = part.kind === "site" ? detail.site_parts?.find((s) => s.part_id === part.id) : undefined;
    const environment = part.id.split("/")[1];
    return {
      part, site,
      name: nameOf(part),
      under: sayUnder(part, detail, site),
      paused: (part.schedules ?? []).length > 0 && part.schedules!.every((s) => !s.enabled),
      change: pending.get(`${part.kind}:${part.id}`),
      missing: part.kind === "site" && environment && !names.has(environment) ? environment : undefined,
    };
  });
}

export interface Look {
  text: string;
  kind: PartKind | "all";
  /** Only what the last release does not have. */
  changed: boolean;
}

export const shownOf = (rows: PartRow[], { text, kind, changed }: Look): PartRow[] => {
  const t = text.trim().toLowerCase();
  return rows.filter((r) => (kind === "all" || r.part.kind === kind) && (!changed || r.change) && (!t || `${r.name} ${r.part.description ?? ""}`.toLowerCase().includes(t)));
};

/** Where a part opens, or "" for one that has no page the reader can see. */
export function pathOf({ kind, id, state }: Part, connection: string, admin: boolean): string {
  if (state !== "ok") return "";
  switch (kind) {
    case "script": return `/automations/${encodeURIComponent(id)}`;
    case "asset": return `/assets/${encodeURIComponent(id)}`;
    case "site": return `/sites/${encodeURIComponent(id.split("/")[0]!)}`;
    case "source": return admin ? `/admin/webhooks/${encodeURIComponent(id)}` : "";
    default: return admin && connection ? `/admin/connections/appdb/${encodeURIComponent(connection)}/migrations` : "";
  }
}
