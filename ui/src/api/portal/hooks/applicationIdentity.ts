import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { appPath, applicationsKey } from "./applications";
import type { ApprovalRequest } from "./approvals";

// An application environment's own identity provider and its sessions
// (#2878): people with no platform account sign in through it on the
// application's addresses. The client secret is a stored secret's name,
// never its value.

/** One environment's identity provider, as the platform keeps it. */
export interface ApplicationIdentityProvider {
  environment: string;
  issuer: string;
  client_id: string;
  /** The stored secret's name. */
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
  updated_by?: string;
  updated_at: string;
}

/** An application's providers and how many live sessions each environment has. */
export interface ApplicationIdentity {
  identity_providers: ApplicationIdentityProvider[];
  sessions: Record<string, number>;
}

/** What a person sets, with why for whoever approves it. */
export interface ApplicationIdentityInput {
  environment: string;
  issuer: string;
  client_id: string;
  client_secret: string;
  scopes: string[];
  claim_subject: string;
  claim_email: string;
  claim_name: string;
  claim_roles: string;
  require_verified_email: boolean;
  session_seconds: number;
  idle_seconds: number;
  signed_out_redirect: string;
  reason?: string;
}

/** What a set did: saved, or waiting on Approvals. */
export interface ApplicationIdentityResult {
  provider: ApplicationIdentityProvider;
  status: "saved" | "awaiting_approval";
  approval?: ApprovalRequest;
}

/** One person signed in through an environment's provider. */
export interface ApplicationSession {
  id: string;
  environment: string;
  issuer: string;
  subject: string;
  email: string;
  email_verified: boolean;
  name: string;
  claims: Record<string, unknown>;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  idle_seconds: number;
}

const identityKey = (app: string) => [...applicationsKey, app, "identity"] as const;
const sessionsKey = (app: string, env: string) => [...applicationsKey, app, "sessions", env] as const;

function envPath(app: string, env: string): string {
  return `${appPath(app)}/environments/${encodeURIComponent(env)}`;
}

/** The application's identity providers, for its owner and administrators. */
export function useApplicationIdentity(app: string, enabled: boolean) {
  return useQuery({
    queryKey: identityKey(app),
    queryFn: () => apiFetch<ApplicationIdentity>(`${appPath(app)}/identity`),
    enabled: enabled && app !== "",
  });
}

/** One environment's live sessions. */
export function useApplicationSessions(app: string, env: string, enabled: boolean) {
  return useQuery({
    queryKey: sessionsKey(app, env),
    queryFn: () => apiFetch<{ sessions: ApplicationSession[] }>(`${envPath(app, env)}/sessions`),
    enabled: enabled && app !== "" && env !== "",
  });
}

function useIdentityWrite<I, O>(fn: (input: I) => Promise<O>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: applicationsKey }),
  });
}

/** Names or changes an environment's provider. */
export function useSetIdentityProvider(app: string) {
  return useIdentityWrite(({ environment, ...body }: ApplicationIdentityInput) =>
    apiFetch<ApplicationIdentityResult>(`${envPath(app, environment)}/identity`, { method: "PUT", body: JSON.stringify(body) }),
  );
}

/** Removes an environment's provider, ending its sessions. */
export function useRemoveIdentityProvider(app: string) {
  return useIdentityWrite((input: { environment: string }) =>
    apiFetch<{ ended: number }>(`${envPath(app, input.environment)}/identity`, { method: "DELETE" }),
  );
}

/** Ends one session (id) or every session of an environment. */
export function useEndSessions(app: string) {
  return useIdentityWrite((input: { environment: string; id?: string }) =>
    apiFetch<{ ended: number }>(
      `${envPath(app, input.environment)}/sessions${input.id ? `/${encodeURIComponent(input.id)}` : ""}`,
      { method: "DELETE" },
    ),
  );
}
