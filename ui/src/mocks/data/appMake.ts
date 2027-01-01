import type { Application, Endpoint, Environment, Finding, FindingPart, NamedMigration, Part, PartKind, Release, SitePart } from "@/api/applications/types";

// How an application of the mock portal is written down.

export const ME = "sarah.chen@example.com";
const MINUTE = 60_000;
export const ago = (minutes: number) => new Date(Date.now() - minutes * MINUTE).toISOString();

export interface MockApp {
  application: Application;
  parts: Part[];
  /** Newest first. */
  releases: Release[];
  migrations: NamedMigration[];
  /** The last migration each environment has. */
  applied: Record<string, number>;
  findings: Finding[];
  sites: SitePart[];
  endpoints: Record<string, Endpoint[]>;
  prepare?: { scripts: number; libraries: number; migrations: number };
  counts: "read" | "reading" | "failed";
  counted?: string;
  projects: { id: string; name: string }[];
  attributes: { filter: string; label: string; values: string[] }[];
  failed?: Record<string, NamedMigration & { by: string; at: string }>;
  waiting?: Record<string, { id: string; question: string; by: string; at: string }>;
  /** The promotions of its owner that an administrator allowed and nobody made yet. */
  approved?: Record<string, { id: string; release: number; by: string; at: string }>;
  shares?: Record<string, string[]>;
  /** Who promoted its releases, when that was not the person who is signed in. */
  promotedBy?: string;
  /** Migrations an earlier release needs that are not applied any more. */
  missing?: NamedMigration[];
  /** A site the next move leaves where it was, "order-pages/prod". */
  leaves?: string;
}

export const keyOf = (kind: string, id: string) => `${kind}:${id}`;

export const env = (name: string, release: number, more: Partial<Environment> = {}): Environment => ({
  name, release, who_may_release: name === "prod" ? "people" : "anyone", released_only: name === "prod", schema: "", version: `v-${name}-1`, updated_by: ME, updated_at: ago(9000), ...more,
});

export const part = (kind: PartKind, id: string, name: string, latest: number | null, more: Partial<Part> = {}): Part => ({
  kind, id, name, state: "ok", latest_version: latest, owner_email: ME, added_by: ME, added_at: ago(500_000), updated_at: ago(3000), ...more,
});

type Seed = Partial<Omit<MockApp, "application">> & { application: Partial<Application> & Pick<Application, "id" | "name" | "description" | "owner_email"> };

export function mockApp({ application, ...rest }: Seed): MockApp {
  const environments = application.environments ?? [env("dev", 0), env("prod", 0)];
  return {
    parts: [], releases: [], migrations: [], findings: [], sites: [], endpoints: {}, counts: "read", projects: [], attributes: [],
    applied: Object.fromEntries(environments.map((e) => [e.name, 0])),
    ...rest,
    application: {
      connection: "", schema: "", current_release: 0, contract_version: 0, secret_connections: [], version: "app-1", created_by: application.owner_email, created_at: ago(600_000), updated_at: ago(60),
      ...application, environments,
    },
  };
}

export const added = (kind: PartKind, part_id: string, to: number, from = 0) => ({ kind, part_id, from, to });

/** Releases of an application whose history nobody looks at closely. */
export function plainReleases(count: number, script: string, latest: number): Release[] {
  return Array.from({ length: count }, (_, i) => {
    const number = i + 1;
    const to = Math.max(1, latest - (count - number));
    const from = number === 1 ? 0 : Math.max(1, to - 1);
    return { number, action: "release" as const, created_by: number % 3 ? ME : "david.park@example.com", created_at: ago((count - i) * 9_500), note: number % 4 ? "" : "Smaller fixes", migration_version: 0, changes: { parts: from === to ? [] : [added("script", script, to, from)], applied: [] } };
  }).reverse();
}

/** An automation as a finding names it. */
export const scriptIn = (role: FindingPart["role"], id: string, label: string): FindingPart => ({ role, node: `script:${id}`, kind: "script", label, id });
