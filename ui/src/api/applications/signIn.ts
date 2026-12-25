import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { useServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { appKey, appPath } from "./one";

// The sign-in service of an environment, for people who have no account here,
// and who is signed in through it (#3372).

export interface SignInService {
  issuer: string;
  client_id: string;
  /** The name of a stored secret, never its value. */
  client_secret: string;
  scopes: string[];
  claim_subject: string;
  claim_email: string;
  claim_name: string;
  claim_roles?: string;
  require_verified_email: boolean;
  session_seconds: number;
  idle_seconds: number;
  signed_out_redirect?: string;
}

const envPath = (app: string, env: string) => `${appPath(app)}/environments/${encodeURIComponent(env)}`;

interface Identity {
  identity_providers: (SignInService & { environment: string })[] | null;
  sessions: Record<string, number> | null;
}

const readServices = (app: string) =>
  apiFetch<Identity>(`${appPath(app)}/identity`).then((a) => ({ of: Object.fromEntries((a.identity_providers ?? []).map((p): [string, SignInService] => [p.environment, p])), signedIn: a.sessions ?? {} }));

/** The sign-in service of each environment, and how many people are signed in. */
export const useSignInServices = (app: string, on: boolean) =>
  useQuery({
    queryKey: [...appKey(app), "sign-in"],
    queryFn: () => readServices(app),
    enabled: on,
  });

export interface SignInFacts {
  /** What is entered at the sign-in service. */
  callbacks: string[] | null;
  /** The secrets the reader may choose. */
  secrets: string[] | null;
  version: string;
  approval?: { id: string; by: string; at: string } | null;
  signed_in: number;
  /** Whether the reader may ask for a check before saving. */
  may_check: boolean;
}

const readFacts = (app: string, env: string) => apiFetch<SignInFacts>(`${envPath(app, env)}/sign-in`);

export const useSignInFacts = (app: string, env: string) =>
  useQuery({ queryKey: [...appKey(app), "sign-in", env], queryFn: () => readFacts(app, env), staleTime: 0 });

/** The service of one environment as it is saved now, with the version that a save goes with. */
export const readSignIn = (app: string, env: string): Promise<{ version: string; service?: SignInService }> =>
  Promise.all([readFacts(app, env), readServices(app)]).then(([facts, services]) => ({ version: facts.version, service: services.of[env] }));

export interface CheckResult {
  outcome: "found" | "works" | "no_answer" | "private_address" | "refused" | "not_saved" | "unclear";
  host?: string;
  detail?: string;
}

export const checkAddress = (app: string, env: string, issuer: string) =>
  apiFetch<CheckResult>(`${envPath(app, env)}/sign-in/check-address`, { method: "POST", body: JSON.stringify({ issuer }) });

/** With the name of a stored secret, or with the secret itself for a service that is not saved yet. */
export type SignInTest = Pick<SignInService, "issuer" | "client_id"> & ({ client_secret: string } | { typed_secret: string });

export const testSignIn = (app: string, env: string, input: SignInTest) =>
  apiFetch<CheckResult>(`${envPath(app, env)}/sign-in/test`, { method: "POST", body: JSON.stringify(input) });

/** What was asked for: saved, or an administrator has to allow it. */
interface Saved {
  status: "saved" | "awaiting_approval";
  provider: SignInService & { version?: string };
}

export const hostOf = (address: string) => address.replace(/^https?:\/\//, "").split("/")[0]!;

export function useSaveSignIn(app: string, env: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: appKey(app) });
  const put = (input: SignInService, version?: string) => apiFetch<Saved>(`${envPath(app, env)}/identity`, { method: "PUT", headers: basedOn(version), body: JSON.stringify(input) });
  return useMutation({
    mutationFn: ({ input, version }: { input: SignInService; old?: SignInService; version?: string }) => put(input, version),
    onSuccess: ({ status, provider }, { input, old }) => {
      again();
      if (status === "saved") toastWithUndo(`People sign in to ${env} with ${hostOf(input.issuer)}`, old && (() => put(old, provider.version)), again);
    },
  });
}

export function useRemoveSignIn(app: string, env: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch(`${envPath(app, env)}/identity`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: appKey(app) });
      toast({ text: `People sign in to ${env} with a portal account` });
    },
  });
}

export interface SignedIn {
  id: string;
  name: string;
  email: string;
  /** What the sign-in service calls the person. */
  subject: string;
  created_at: string;
  last_seen_at: string;
  ends_at: string;
}

export const useSignedIn = (app: string, env: string, state: ListState) =>
  useServerList<SignedIn>({ queryKey: [...appKey(app), "signed-in", env], path: `${envPath(app, env)}/sessions/list`, state });

/** Signs one person out, or everyone when no one is named. */
export function useSignOut(app: string, env: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (who: SignedIn | null) => apiFetch<{ ended: number }>(`${envPath(app, env)}/sessions${who ? `/${encodeURIComponent(who.id)}` : ""}`, { method: "DELETE" }),
    onSuccess: ({ ended }, who) => {
      void qc.invalidateQueries({ queryKey: appKey(app) });
      toast({ text: who ? `${who.name || "The person"} was signed out` : `${plural(ended, "person", "people")} signed out` });
    },
  });
}
