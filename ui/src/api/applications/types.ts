// What the server says about applications (#3366 to #3377).

export type Action = "release" | "rollback" | "import" | "pin";
export type MoveAction = Action | "promote";
/** People and assistants, or people only. */
export type ReleasedBy = "anyone" | "people";
/** With each release of the application, or by itself. */
export type SiteMode = "coupled" | "linked";
export type PartKind = "script" | "source" | "site" | "schema" | "asset";

export interface Environment {
  name: string;
  /** 0 before its first release. */
  release: number;
  who_may_release: ReleasedBy;
  released_only: boolean;
  schema: string;
  version?: string;
  updated_by?: string;
  updated_at?: string;
}

export interface Application {
  id: string;
  name: string;
  description: string;
  owner_email: string;
  connection: string;
  schema: string;
  current_release: number;
  /** The number of its interface, which its sites are checked against. */
  contract_version?: number;
  environments: Environment[];
  secret_connections?: string[];
  /** Goes with a save, so that it is refused when somebody saved since. */
  version?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

/** What a release or the application's own settings changed: a part from one version to another. `from` is 0 for a new part. */
export interface PartChange {
  kind: PartKind;
  id: string;
  name?: string;
  from: number;
  to: number;
}

export interface NamedMigration {
  version: number;
  name?: string;
  reversible?: boolean;
}

export interface Release {
  number: number;
  action: Action;
  note?: string;
  created_by: string;
  created_at: string;
  by_agent?: boolean;
  /** How a person allowed what an assistant prepared. */
  decided_by?: "elicitation" | "approval" | "";
  /** Where it runs now. */
  environments?: string[];
  /** The release a rollback went back to. */
  restored?: number;
  migration_version?: number;
  changes?: {
    parts?: { kind: PartKind; part_id: string; from: number; to: number }[] | null;
    applied?: number[] | null;
    reverted?: number[] | null;
    migrations_kept?: string;
    /** Problems that were known when it was released all the same. */
    forced?: string[] | null;
  };
}

/** Something to look at in the application. One that `blocks` stops a release. */
export interface Finding {
  kind: string;
  node?: string;
  message: string;
  blocks: boolean;
  /** What it is about, in the order the message names them. */
  parts?: FindingPart[] | null;
}

export interface FindingPart {
  role: "reads" | "may_write" | "uses" | "table" | "library";
  node: string;
  kind: "script" | "library" | "table";
  label: string;
  /** An automation's id. A table has none. */
  id?: string;
}

export interface PartSchedule {
  cron_spec: string;
  timezone: string;
  enabled: boolean;
}

export interface Part {
  kind: PartKind;
  id: string;
  /** deleted: the thing itself is gone. */
  state: "ok" | "deleted" | "closed";
  name?: string;
  description?: string;
  owner_email?: string;
  updated_at?: string;
  latest_version: number | null;
  schedules?: PartSchedule[] | null;
  /** The webhook sources an automation listens to. */
  event_sources?: string[] | null;
  requests_last_day?: number;
  added_by: string;
  added_at: string;
}

export interface SitePart {
  part_id: string;
  release_mode: SiteMode;
  /** The version of the site people see, and the newest. */
  serves: number;
  step: number;
  contract?: string;
  compatible: boolean;
}

export interface ScriptPart {
  id: string;
  name?: string;
  /** The version each environment runs. */
  pinned: Record<string, number>;
  latest_version: number;
  /** Why it is not run by the application. */
  reason?: string;
}

export interface Endpoint {
  name: string;
  script: string;
  methods: string[];
  path: string;
  auth_mode: string;
  urls: string[];
}

export interface EnvironmentSchema {
  environment: string;
  schema: string;
  migration_version: number;
  pending: number[] | null;
  problem?: string;
}

export interface SchemaView {
  connection: string;
  schema: string;
  migration_version: number;
  released_version: number;
  pending: number[] | null;
  problem?: string;
  note?: string;
  environments?: EnvironmentSchema[] | null;
}

/** One application, whole. */
export interface ApplicationDetail {
  application: Application;
  parts: Part[];
  current_release: Release | null;
  pending: { kind: PartKind; part_id: string; from: number; to: number }[] | null;
  schema?: SchemaView;
  findings: Finding[] | null;
  /** The findings as text. More than they are when something could not be checked. */
  problems: string[] | null;
  site_parts?: SitePart[] | null;
  script_parts?: ScriptPart[] | null;
  endpoints?: Record<string, Endpoint[] | null>;
  /** How many of its parts still name its tables in full, so that it cannot have a second environment. */
  prepare?: { scripts: number; libraries: number; migrations: number };
}

/** A migration that the database refused. */
export interface MigrationFailure {
  migration: number;
  statement?: number;
  statements?: number;
  sql?: string;
  sqlstate: string;
  condition?: string;
  message: string;
  detail?: string;
  hint?: string;
}

/** What a refusal can say beside its sentence. */
export interface Refusal {
  /** Its code after the last colon, such as "site-contract". Never decide by `detail`. */
  type?: string;
  detail?: string;
  /** Sites that stopped a release, and whether it can be released anyway. */
  sites?: { part_id: string; release?: number; works_with?: string; contract?: number }[];
  can_force?: boolean;
  failure?: MigrationFailure;
  stays_applied?: number[];
}

export const refusalOf = (error: unknown): Refusal => ((error as { body?: Refusal } | null)?.body ?? {});
