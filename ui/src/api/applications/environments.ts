import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import { appKey, appPath } from "./one";
import { startJob } from "./jobs";
import type { Application, Environment, MoveAction, NamedMigration, ReleasedBy } from "./types";

// The places an application runs in (#3370), and getting it ready for a
// second one (#3371).

export interface EnvironmentFacts {
  name: string;
  release: number;
  /** The environment releases come from, none for the first. */
  before?: string;
  behind: number;
  same: boolean;
  /** The release a promotion brings. */
  promote?: number;
  addresses: string[] | null;
  shares_with: string[] | null;
  /** Null for who is neither the owner nor an administrator. */
  connections: string[] | null;
  moved?: { action: MoveAction; by: string; by_agent: boolean; at: string };
  failed?: NamedMigration & { by: string; at: string };
  waiting?: { id: string; question: string; by: string; at: string };
  /** An administrator allowed the promotion of this release, and it was not made yet. Told to the owner. */
  approved?: { id: string; release: number; by: string; at: string };
}

export const useEnvironmentFacts = (app: string) =>
  useQuery({ queryKey: [...appKey(app), "environment-facts"], queryFn: () => apiFetch<{ environments: EnvironmentFacts[] | null }>(`${appPath(app)}/environment-facts`).then((a) => a.environments ?? []) });

const envPath = (app: string, env: string) => `${appPath(app)}/environments/${encodeURIComponent(env)}`;

export interface NewEnvironment {
  name: string;
  /** The one it comes after, empty for the first place. */
  after: string;
  who_may_release: ReleasedBy;
  released_only: boolean;
  schema?: string;
}

/** Environments change what the whole application shows, so all of it is read again. */
function useAgain(app: string) {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: appKey(app) });
}

/** Only administrators remove an environment, so only they get an undo. */
export function useAddEnvironment(app: string, admin: boolean) {
  const again = useAgain(app);
  return useMutation({
    mutationFn: (env: NewEnvironment) => apiFetch<Application>(`${appPath(app)}/environments`, { method: "POST", body: JSON.stringify(env) }),
    onSuccess: (_saved, { name }) => {
      again();
      toastWithUndo(`${name} was added`, admin ? () => apiFetch(envPath(app, name), { method: "DELETE" }) : undefined, again, `${name} was removed again`);
    },
  });
}

export type EnvironmentRules = Partial<Pick<Environment, "who_may_release" | "released_only">>;

export function useEditEnvironment(app: string, env: Environment) {
  const again = useAgain(app);
  const put = (rules: EnvironmentRules, version?: string) => apiFetch<Application>(envPath(app, env.name), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(rules) });
  return useMutation({
    mutationFn: ({ rules, over }: { rules: EnvironmentRules; over?: boolean }) => put(rules, over ? undefined : env.version),
    onSuccess: (saved) => {
      again();
      const { who_may_release, released_only } = env;
      toastWithUndo("Settings saved", () => put({ who_may_release, released_only }, saved.environments.find((e) => e.name === env.name)?.version), again);
    },
  });
}

/** Gives an environment that shares its tables empty ones of its own. */
export function useOwnTables(app: string) {
  const again = useAgain(app);
  return useMutation({
    mutationFn: ({ env, version }: { env: string; version?: string }) => apiFetch<Application>(envPath(app, env), { method: "PATCH", headers: basedOn(version), body: JSON.stringify({ own_schema: true }) }),
    onSuccess: again,
  });
}

export function useRemoveEnvironment(app: string) {
  const again = useAgain(app);
  return useMutation({ mutationFn: (env: string) => apiFetch<Application>(envPath(app, env), { method: "DELETE" }), onSuccess: again });
}

export interface PreparedFile {
  kind: "script" | "library" | "migration";
  id: string;
  name: string;
  version: number;
  /** How often it names the schema. */
  names: number;
  before: string;
  after: string;
  /** The recorded runs the new text was tried with. */
  replayed: string[] | null;
  differences: string[] | null;
  refusal?: string;
  saved?: number;
}

export interface PreparePlan {
  application: string;
  schema: string;
  files: PreparedFile[] | null;
  /** The name inside a text the code uses. A person has to look at these. */
  values: { kind: PreparedFile["kind"]; name: string; line: number; text: string }[] | null;
  ready: boolean;
  saved: boolean;
  version: string;
}

/** Read while its window is open. It tries the changed code, which can take minutes. */
export const usePreparePlan = (app: string, on: boolean) =>
  useQuery({ queryKey: [...appKey(app), "prepare"], queryFn: ({ signal }) => apiFetch<PreparePlan>(`${appPath(app)}/prepare`, { signal }), enabled: on, staleTime: 0, gcTime: 0, retry: false });

export const savePrepared = (app: string, version: string) => startJob(`${appPath(app)}/prepare`, {}, basedOn(version));
