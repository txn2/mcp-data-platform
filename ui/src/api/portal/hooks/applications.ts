import type { WhoMayRelease } from "@/components/patterns/WhoMayRelease";
import type { ApplicationDiagram, ApplicationFinding } from "./applicationDiagramTypes";
import type { ApplicationEndpoint } from "./applicationEndpoints";
import type { ApplicationEnvironmentSchema, ApplicationPrepareCounts } from "./applicationEnvironments";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { attachmentName, type ApplicationBundle } from "./applicationBundle";
import { apiFetch, apiFetchRaw, ApiError } from "../client";

// Applications (#2411): one record naming what a system built on the platform
// is made of -- an application database schema, managed scripts, webhook
// sources and portal assets -- and the releases that pin each script's and
// asset's version. Everyone signed in reads; the owner and administrators edit
// the record and its parts; only administrators release, roll back, export and
// import. The server enforces every one of those rules; the page only hides
// the controls a caller would be refused.

/**
 * The kinds of thing an application is made of. A schema part (#2539) is the
 * application database schema the application holds, by "<connection>/<schema>".
 */
export type ApplicationPartKind = "script" | "asset" | "source" | "schema" | "site";

/** A site part's release mode (#2679). */
export type ApplicationReleaseMode = "linked" | "coupled";

export interface ApplicationPart {
  kind: ApplicationPartKind;
  id: string;
  added_by: string;
  added_at: string;
  /** A site part's: linked (moved only by the site) or coupled (moved by every release). */
  release_mode?: ApplicationReleaseMode;
}

/** One site part as the Parts card and the release dialog read it (#2679). */
export interface ApplicationSitePart {
  part_id: string;
  release_mode: ApplicationReleaseMode;
  /** The release the environment serves, 0 for none. */
  serves: number;
  /** The release a release moving it points it at, 0 for none. */
  step: number;
  /** The range that release declares for this application, "" for none. */
  contract: string;
  compatible: boolean;
}

export interface Application {
  id: string;
  name: string;
  description: string;
  owner_email: string;
  connection: string;
  schema: string;
  /** The migration version the schema had applied when it was added; a rollback reverts nothing at or below it. */
  schema_adopted_version: number;
  /** The release in force, 0 before the first one. */
  current_release: number;
  /** The contract version its front ends call (#2679); 0 declares none. */
  contract_version?: number;
  created_by: string;
  created_at: string;
  updated_at: string;
  parts: ApplicationPart[];
  /**
   * Where it runs, in promotion order (#2696): a release lands in the first,
   * a promote copies an environment's release to the next, and the last is
   * what /endpoints/<name> serves.
   */
  environments?: ApplicationEnvironment[];
  /** What its status reports, in the list (#2950). */
  counts?: ApplicationCounts;
}

/**
 * An application in the list (#3043): its record and how many parts it has.
 * The parts themselves are on the application's own page.
 */
export interface ApplicationSummary extends Omit<Application, "parts"> {
  part_count: number;
}

/** How many of each thing an application's status reports; a zero says nothing when known is false. */
export interface ApplicationCounts {
  known: boolean;
  problems: number;
  /** Findings that would refuse a release. */
  blocking: number;
  unreleased: number;
  migrations: { environment: string; pending: number }[];
}

/** One place an application runs (#2696). */
export interface ApplicationEnvironment {
  name: string;
  /** The release it runs, 0 for none yet. */
  release: number;
  /** Who releases into it (#2938): anyone who manages the application, agents and scripts included, or people. */
  who_may_release: WhoMayRelease;
  /** Only the script versions its release holds run in it (#2938). */
  released_only: boolean;
  /** The schema its runs read and write (#2709); empty with none. */
  schema?: string;
  updated_by: string;
  updated_at: string;
}

/** One part's pinned version in a release. */
export interface ApplicationPin {
  kind: ApplicationPartKind;
  part_id: string;
  version: number;
}

/** A part whose pin a release changed, or would change. */
export interface ApplicationPinChange {
  kind: ApplicationPartKind;
  part_id: string;
  from: number;
  to: number;
}

export interface ApplicationChanges {
  parts: ApplicationPinChange[];
  applied: number[];
  reverted: number[];
  migrations_kept?: string;
  /** Site parts an administrator released over though they excluded the contract (#2679). */
  forced?: string[];
  /** How a person let an agent's move go ahead (#2968): asked in the agent's client, or a request approved in Approvals. */
  decided_by?: "elicitation" | "approval";
}

/** pin is a release the platform made to hold an environment at what it ran (#3244). */
export type ApplicationReleaseAction = "release" | "rollback" | "import" | "pin";

export interface ApplicationRelease {
  number: number;
  action: ApplicationReleaseAction;
  migration_version: number;
  /** The release a rollback restored. */
  restored?: number;
  changes: ApplicationChanges;
  note?: string;
  created_by: string;
  created_at: string;
  pins: ApplicationPin[];
}

/** One page of the applications; total counts them all. */
export interface ApplicationList {
  applications: ApplicationSummary[];
  total: number;
}

/** How a part reads to the caller (#2527). */
export type ApplicationPartState = "ok" | "deleted" | "not_visible";

/**
 * One part as the application's page shows it (#2527): its name and the facts
 * its description line is built from. A part that is gone, or an asset the
 * caller cannot open, carries its state and no name.
 */
export interface ApplicationPartView {
  kind: ApplicationPartKind;
  id: string;
  state: ApplicationPartState;
  name?: string;
  description?: string;
  /** The newest version; null for a webhook source and a part not read. */
  latest_version: number | null;
  owner_email?: string;
  /** A script's schedule handlers (#2434). */
  schedules?: { cron_spec: string; timezone: string; enabled: boolean }[];
  /** The webhook sources a script runs for (#2434). */
  event_sources?: string[];
  content_type?: string;
  updated_at?: string;
  /** Requests a webhook source accepted in the last day; administrators only. */
  requests_last_day?: number;
  /** A webhook source saved disabled until the release that creates its outbox table (#3152). */
  waiting?: ApplicationOutboxWait;
  added_by: string;
  added_at: string;
}

/** What a webhook source part waits for: its outbox table and the environment whose release creates it. */
export interface ApplicationOutboxWait {
  table: string;
  /** The environment whose schema holds the table. */
  environment: string;
  /** Whether that environment has run a release. */
  released: boolean;
}

/** A script, asset or webhook source the caller may add to an application. */
export interface ApplicationCandidate {
  kind: ApplicationPartKind;
  id: string;
  name: string;
  owner_email?: string;
  content_type?: string;
  updated_at?: string;
  /** The application the part already belongs to, which refuses it here. */
  application?: { id: string; name: string };
}

export interface ApplicationCandidates {
  candidates: ApplicationCandidate[];
  counts: Partial<Record<ApplicationPartKind, number>>;
}

/**
 * The schema part as an application's page shows it (#2539): where its
 * migrations stand, what the current release recorded, and the database role
 * the application's scripts log in as.
 */
export interface ApplicationSchemaView {
  connection: string;
  schema: string;
  /** The highest migration applied in the database. */
  migration_version: number;
  /** The migration version the current release recorded. */
  released_version: number;
  /** The migrations a release would apply. */
  pending: number[];
  adopted_version: number;
  /** The role the application's scripts log in as; empty when it has none. */
  run_role: string;
  /** The role the run role is granted; empty while the schema's migrations define none. */
  write_role: string;
  /** What the run role still needs. */
  note?: string;
  /** Set when the migrations could not be read. */
  problem?: string;
  /** The schema each environment runs in and where its migrations stand there (#2709). */
  environments?: ApplicationEnvironmentSchema[];
}

/** An application's page: where it stands and its releases, newest first. */
export interface ApplicationDetail {
  application: Application;
  /** Each part as the caller reads it, in application.parts order. */
  parts: ApplicationPartView[];
  current_release: ApplicationRelease | null;
  pending: ApplicationPinChange[];
  migrations?: { applied: number; pending: number[] };
  /** The schema part; absent when the application holds no schema. */
  schema?: ApplicationSchemaView;
  problems: string[];
  /**
   * What the diagram of the application's newest versions finds (#2540); each
   * finding's message is also in problems. One that does not block is advice:
   * a release is not refused for it.
   */
  findings: ApplicationFinding[];
  releases: ApplicationRelease[];
  /** Each site part's mode, served and step release and compatibility (#2679). */
  site_parts?: ApplicationSitePart[];
  /** How many files name the schema or roles (#2709); absent with no schema. */
  prepare?: ApplicationPrepareCounts;
  /** By environment, the endpoints it serves and their URLs (#2822). */
  endpoints?: Record<string, ApplicationEndpoint[]>;
  /** Each script part and the version each environment's release pins (#2983). */
  script_parts?: ApplicationScriptPart[];
}

/** A script part's name and the version each environment's release pins of it. */
export interface ApplicationScriptPart {
  id: string;
  state: string;
  name?: string;
  latest_version: number | null;
  /** By environment name; an environment pinning none of it is absent. */
  pinned: Record<string, number>;
}


export type {
  ApplicationDiagram,
  ApplicationDiagramChange,
  ApplicationDiagramGroup,
  ApplicationDiagramLink,
  ApplicationDiagramNode,
  ApplicationFinding,
  ApplicationLinkKind,
  ApplicationNodeKind,
} from "./applicationDiagramTypes";

export interface ApplicationCreateInput {
  name: string;
  description: string;
  connection?: string;
  schema?: string;
  /** The environments in promotion order; one, prod, when omitted (#2696). */
  environments?: string[];
}

export interface ApplicationImportResult {
  application: string;
  created: boolean;
  release: ApplicationRelease | null;
  scripts: Record<string, string>;
  assets: Record<string, string>;
}

export const applicationsKey = ["applications"] as const;
export const applicationKey = (app: string) => [...applicationsKey, app] as const;

const BASE = "/applications";

export function appPath(app: string): string {
  return `${BASE}/${encodeURIComponent(app)}`;
}

/** How many applications one request of the list asks for. */
const PAGE = 100;

function applicationsPage(offset: number): Promise<ApplicationList> {
  return apiFetch<ApplicationList>(`${BASE}?${new URLSearchParams({ limit: String(PAGE), offset: String(offset) })}`);
}

/**
 * fetchApplications reads every application (#3043). The route answers a page
 * at a time, and the portal's list, its search and its filters cover them all.
 * One created or deleted between two pages can shift a name onto both, so an
 * application is kept once.
 */
export async function fetchApplications(): Promise<ApplicationList> {
  const first = await applicationsPage(0);
  const offsets: number[] = [];
  for (let at = PAGE; at < first.total; at += PAGE) offsets.push(at);
  const rest = await Promise.all(offsets.map(applicationsPage));
  const byId = new Map([first, ...rest].flatMap((p) => p.applications).map((a) => [a.id, a] as const));
  return { applications: [...byId.values()], total: byId.size };
}

export function useApplications() {
  return useQuery({
    queryKey: applicationsKey,
    queryFn: fetchApplications,
  });
}

export function useApplication(app: string) {
  return useQuery({
    queryKey: applicationKey(app),
    queryFn: () => apiFetch<ApplicationDetail>(appPath(app)),
    enabled: app !== "",
  });
}

/**
 * useApplicationDiagram draws an application at one version: current (the
 * current release's pins), latest (each part's newest version) or a release's
 * number, marked against compare when one is given.
 */
export function useApplicationDiagram(app: string, version: string, compare: string | null, enabled = true) {
  const query = new URLSearchParams({ version });
  if (compare) query.set("compare", compare);
  return useQuery({
    queryKey: [...applicationKey(app), "diagram", version, compare ?? ""] as const,
    queryFn: () => apiFetch<ApplicationDiagram>(`${appPath(app)}/diagram?${query.toString()}`),
    enabled: enabled && app !== "",
  });
}

/** One schema of an application database connection, and the application holding it. */
export interface ApplicationSchemaChoice {
  name: string;
  held_by?: string;
}

/** An application database connection the caller reaches, with its schemas (#2491). */
export interface ApplicationDatabaseChoice {
  connection: string;
  description?: string;
  schemas: ApplicationSchemaChoice[];
  /** Set when the schemas could not be read; a new name can still be entered. */
  problem?: string;
}

export function useApplicationDatabases(enabled = true) {
  return useQuery({
    queryKey: ["application-databases"],
    queryFn: () =>
      apiFetch<{ connections: ApplicationDatabaseChoice[] }>("/application-databases").then(
        (r) => r.connections,
      ),
    enabled,
  });
}

/** The rule an application's name follows, as the server checks it. */
export const APPLICATION_NAME_RE = /^[a-z][a-z0-9-]{0,62}$/;

export function useCreateApplication() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: ApplicationCreateInput) =>
      apiFetch<Application>(BASE, { method: "POST", body: JSON.stringify(input) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: applicationsKey }),
  });
}

// Every write on one application changes its page and, through its parts or
// current release, the listing, so each invalidates the whole family.
export function useApplicationWrite<I, O>(fn: (input: I) => Promise<O>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: applicationsKey }),
  });
}

export function useUpdateApplication(app: string) {
  return useApplicationWrite((input: { description?: string; owner_email?: string; contract_version?: number }) =>
    apiFetch<Application>(appPath(app), { method: "PATCH", body: JSON.stringify(input) }),
  );
}

/** What renaming an application to a name changes (#2875), said before it is made. */
export interface ApplicationRenamePreview {
  application: string;
  to: string;
  /** Why the rename would be refused; absent when it would not. */
  problem?: string;
  address_now?: string;
  address_after?: string;
  changes: string[];
  unchanged: string[];
  waits_on_person: boolean;
}

/** The preview of renaming app to to, read once to is a name worth asking about. */
export function useApplicationRenamePreview(app: string, to: string) {
  return useQuery({
    queryKey: [...applicationKey(app), "rename", to] as const,
    queryFn: () => apiFetch<ApplicationRenamePreview>(`${appPath(app)}/rename?to=${encodeURIComponent(to)}`),
    enabled: to !== "",
  });
}

/** Renames an application (#2875); its page and the listing are read again. */
export function useRenameApplication(app: string) {
  return useApplicationWrite((name: string) =>
    apiFetch<Application>(appPath(app), { method: "PATCH", body: JSON.stringify({ rename_to: name }) }),
  );
}

/** nameProblem is why a name breaks the rule an application's name follows, "" when it does not. */
export function applicationNameProblem(name: string): string {
  if (!APPLICATION_NAME_RE.test(name)) return "A name starts with a lowercase letter, then lowercase letters, digits and hyphens, at most 63.";
  if (name.includes("--")) return '"--" is kept for site environment addresses; use single hyphens.';
  return "";
}

export function useDeleteApplication(app: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<{ deleted: string }>(appPath(app), { method: "DELETE" }),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: applicationKey(app) });
      return queryClient.invalidateQueries({ queryKey: applicationsKey });
    },
  });
}

/** The parts the caller may add to an application whose name contains q. */
export function useApplicationCandidates(app: string, q: string, enabled = true) {
  return useQuery({
    queryKey: [...applicationKey(app), "candidates", q] as const,
    queryFn: () =>
      apiFetch<ApplicationCandidates>(
        `${appPath(app)}/candidates${q ? `?q=${encodeURIComponent(q)}` : ""}`,
      ),
    enabled: enabled && app !== "",
  });
}

/** The outcome of adding one part: null when added, else why not. */
export type PartAddOutcome = { kind: ApplicationPartKind; id: string; error: string | null };

/**
 * useAddApplicationParts adds several parts, one request each, and reports
 * each part's outcome: a part the server refuses does not stop the rest.
 */
export function useAddApplicationParts(app: string) {
  return useApplicationWrite(async (parts: { kind: ApplicationPartKind; id: string }[]) => {
    const out: PartAddOutcome[] = [];
    for (const p of parts) {
      try {
        await apiFetch<Application>(`${appPath(app)}/parts`, {
          method: "POST",
          body: JSON.stringify(p),
        });
        out.push({ ...p, error: null });
      } catch (e) {
        out.push({ ...p, error: e instanceof Error && e.message ? e.message : "The part could not be added" });
      }
    }
    return out;
  });
}

export function useAddApplicationPart(app: string) {
  return useApplicationWrite((input: { kind: ApplicationPartKind; id: string }) =>
    apiFetch<Application>(`${appPath(app)}/parts`, { method: "POST", body: JSON.stringify(input) }),
  );
}

export function useRemoveApplicationPart(app: string) {
  return useApplicationWrite((input: { kind: ApplicationPartKind; id: string }) =>
    apiFetch<Application>(
      `${appPath(app)}/parts/${encodeURIComponent(input.kind)}/${encodeURIComponent(input.id)}`,
      { method: "DELETE" },
    ),
  );
}

/** The options a release takes (#2679). */
export interface ApplicationReleaseInput {
  note?: string;
  /** Site parts this release moves besides the coupled ones. */
  move_sites?: string[];
  /** Release over a site part that excludes the contract; recorded. */
  force?: boolean;
}

export function useReleaseApplication(app: string) {
  return useApplicationWrite((input: ApplicationReleaseInput) =>
    apiFetch<ApplicationRelease>(`${appPath(app)}/release`, {
      method: "POST",
      body: JSON.stringify({
        ...(input.note ? { note: input.note } : {}),
        ...(input.move_sites?.length ? { move_sites: input.move_sites } : {}),
        ...(input.force ? { force: true } : {}),
      }),
    }),
  );
}

/** useSetSitePartMode makes a site part linked or coupled (#2679). */
export function useSetSitePartMode(app: string) {
  return useApplicationWrite((input: { id: string; release_mode: ApplicationReleaseMode }) =>
    apiFetch<Application>(`${appPath(app)}/parts/site/${encodeURIComponent(input.id)}`, {
      method: "PATCH",
      body: JSON.stringify({ release_mode: input.release_mode }),
    }),
  );
}

export function useRollbackApplication(app: string) {
  return useApplicationWrite((input: { to_release?: number }) =>
    apiFetch<ApplicationRelease>(`${appPath(app)}/rollback`, {
      method: "POST",
      body: JSON.stringify(input.to_release ? { to_release: input.to_release } : {}),
    }),
  );
}

export function useImportApplication() {
  return useApplicationWrite((input: { bundle: ApplicationBundle; map: Record<string, string> }) =>
    apiFetch<ApplicationImportResult>(`${BASE}/import`, {
      method: "POST",
      body: JSON.stringify(input),
    }),
  );
}

/**
 * downloadApplicationExport fetches a release's bundle and hands it to the
 * browser as a file. The route answers with an attachment; reading it through
 * the client keeps the API-key header and CSRF handling the other calls use.
 */
export async function downloadApplicationExport(app: string, release?: number): Promise<void> {
  const query = release ? `?release=${release}` : "";
  const res = await apiFetchRaw(`${appPath(app)}/export${query}`, { method: "GET" });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({ detail: res.statusText }))) as {
      detail?: string;
    };
    throw new ApiError(res.status, body.detail || res.statusText, body);
  }
  const filename = attachmentName(res.headers.get("Content-Disposition")) ?? `${app}-application.json`;
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
export * from "./applicationBundle";
