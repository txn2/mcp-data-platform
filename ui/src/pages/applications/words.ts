import type { AppNote, NoteKind } from "@/api/applications/list";
import type { Environment, Finding, PartChange, PartKind, Release } from "@/api/applications/types";
import type { APPLICATION_TABS } from "@/lib/portalRoutes";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

// The words of the pages of applications, and their addresses.

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

export const PAGE = "/applications";
/** "diagram" is an older address of the flow. */
export type Tab = Exclude<(typeof APPLICATION_TABS)[number], "diagram">;
export const tabAt = (part: string | undefined): Tab => (!part || part === "diagram" ? "flow" : (part as Tab));
export const pageOf = (app: string, tab: Tab = "flow", search = "") => `${PAGE}/${encodeURIComponent(app)}${tab === "flow" ? "" : `/${tab}`}${search}`;

export const NOTE_TONE: Record<NoteKind, Tone> = { problems: "warn", blocked: "bad", failed_migration: "bad", migrations: "warn", unreleased: "wait", unknown: "warn", reading: "off", released: "ok", nothing: "off" };

const NOTES: Record<NoteKind, (n: AppNote & { count: number }) => string> = {
  problems: ({ count }) => plural(count, "problem"),
  blocked: ({ count }) => `${plural(count, "problem")} ${count === 1 ? "stops" : "stop"} a release`,
  failed_migration: ({ version, environment }) => `Migration ${version} failed${environment ? ` in ${environment}` : ""}`,
  migrations: ({ count, environment }) => `${plural(count, "migration")} waiting in ${environment}`,
  unreleased: ({ count }) => plural(count, "unreleased part"),
  unknown: () => "Status not available",
  reading: () => "Reading the status",
  released: () => "Everything is released",
  nothing: () => "Nothing to release yet",
};

/** "2 unreleased parts" */
export const sayNote = ({ count = 0, ...note }: AppNote): string => (NOTES[note.kind] ?? NOTES.unknown)({ ...note, count });

/** What a status is called where it narrows the list. */
export const NOTE_FILTER: Record<string, string> = {
  problems: "Has problems", blocked: "Release blocked", failed_migration: "A migration failed", migrations: "Has migrations waiting", unreleased: "Has unreleased parts", unknown: "Status not available", reading: "Status is being read",
  released: "Everything is released", nothing: "Nothing to release yet",
};

export const KINDS: Record<PartKind, { one: string; many: string }> = {
  script: { one: "automation", many: "automations" },
  source: { one: "webhook source", many: "webhook sources" },
  site: { one: "site", many: "sites" },
  schema: { one: "database schema", many: "database tables" },
  asset: { one: "asset", many: "assets" },
};

/** "store-web/prod" is "store-web, prod". */
export const siteName = (id: string) => id.split("/").join(", ");
export const nameOfChange = ({ kind, id, name }: Pick<PartChange, "kind" | "id" | "name">) => (kind === "site" ? siteName(id) : name || `${KINDS[kind].one} that was deleted`);

/** "version 10 to 11", or "new, version 1" */
export function sayVersions({ from, to }: Pick<PartChange, "from" | "to">): string {
  if (from === 0) return `new, version ${to}`;
  return to === 0 ? "removed" : `version ${from} to ${to}`;
}

/** The sentence of a problem names two automations at most and counts the rest. */
export const namedAutomations = ({ parts }: Finding) => (parts ?? []).filter((p) => p.id).slice(0, 2).map(({ id, label }) => ({ label, path: `/automations/${encodeURIComponent(id!)}` }));

export const sayRelease = (n: number) => (n ? `Release ${n}` : "Never released");

/** "Release 15 in dev, release 14 in prod" */
export function sayWhereItRuns(environments: Pick<Environment, "name" | "release">[]): string {
  if (environments.every((e) => e.release === 0)) return "Never released";
  const ends = environments.length > 2 ? [environments[0]!, environments[environments.length - 1]!] : environments;
  const text = ends.map((e) => (e.release ? `release ${e.release} in ${e.name}` : `not in ${e.name} yet`)).join(", ");
  return text[0]!.toUpperCase() + text.slice(1);
}

/** Who allowed what an assistant prepared. */
export const byAssistant = ({ by_agent, decided_by }: Pick<Release, "by_agent" | "decided_by">) =>
  by_agent ? (decided_by ? "An assistant prepared it, and this person allowed it" : "An assistant did it for this person") : "";

/** An environment's own name is typed by people; a sentence quotes what could be read as a word of it. */
export const quoted = (name: string) => `“${name}”`;

/** A problem in the words of the server, which may start small and end without a stop. An address keeps its small letters. */
export const sentence = (text: string) => {
  const t = text.trim();
  const start = /^https?:/.test(t) ? t : `${t[0]?.toUpperCase()}${t.slice(1)}`;
  return t ? `${start}${/[.!?]$/.test(t) ? "" : "."}` : "";
};
