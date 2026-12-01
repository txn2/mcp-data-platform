import { http, HttpResponse } from "msw";
import type {
  ApplicationIdentityInput,
  ApplicationIdentityProvider,
  ApplicationSession,
} from "@/api/portal/hooks/applicationIdentity";

// An application environment's own identity provider and its sessions
// (#2878):
//   GET    /portal/applications/:app/identity
//   PUT    /portal/applications/:app/environments/:env/identity
//   DELETE /portal/applications/:app/environments/:env/identity
//   GET    /portal/applications/:app/environments/:env/sessions
//   DELETE /portal/applications/:app/environments/:env/sessions[/:id]
// The shop application's dev names a provider with two people signed in;
// its prod requires approval, so naming one there waits in Approvals.

const BASE = "/api/v1/portal/applications";
const now = () => new Date().toISOString();
const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();
const hoursFromNow = (h: number) => new Date(Date.now() + h * 3_600_000).toISOString();

const providers: Record<string, ApplicationIdentityProvider[]> = {
  "app-shop": [
    {
      environment: "dev", issuer: "https://auth.example-business.com/realms/staff", client_id: "shop-dev",
      client_secret: "shop-dev-oidc", scopes: ["openid", "email", "profile"], claim_subject: "sub", claim_email: "email",
      claim_name: "name", claim_roles: "realm_access.roles", require_verified_email: true, session_seconds: 28800,
      idle_seconds: 3600, signed_out_redirect: "/", updated_by: "sarah.chen@example.com", updated_at: minutesAgo(600),
    },
  ],
};

const sessions: Record<string, ApplicationSession[]> = {
  "app-shop/dev": [
    {
      id: "as_3f9c0d2a7b1e", environment: "dev", issuer: "https://auth.example-business.com/realms/staff",
      subject: "8f1c9d2e-0000-4000-8000-1234a20e", email: "dana@example-business.com", email_verified: true, name: "Dana Ortiz",
      claims: { roles: ["grants-admin"] }, created_at: minutesAgo(120), last_seen_at: minutesAgo(2), expires_at: hoursFromNow(6), idle_seconds: 3600,
    },
    {
      id: "as_77c1a0b3d4e5", environment: "dev", issuer: "https://auth.example-business.com/realms/staff",
      subject: "03bd4f11-0000-4000-8000-5678077c1", email: "lee.park@example-business.com", email_verified: true, name: "Lee Park",
      claims: {}, created_at: minutesAgo(50), last_seen_at: minutesAgo(25), expires_at: hoursFromNow(7), idle_seconds: 3600,
    },
  ],
};

const appOf = (ref: string) => (ref === "shop" ? "app-shop" : ref === "intake" ? "app-intake" : ref);

export const applicationIdentityHandlers = [
  http.get(`${BASE}/:app/identity`, ({ params }) => {
    const id = appOf(String(params.app));
    const list = providers[id] ?? [];
    const counts: Record<string, number> = {};
    for (const p of list) counts[p.environment] = (sessions[`${id}/${p.environment}`] ?? []).length;
    return HttpResponse.json({ identity_providers: list, sessions: counts });
  }),

  http.put(`${BASE}/:app/environments/:env/identity`, async ({ params, request }) => {
    const id = appOf(String(params.app));
    const env = String(params.env);
    const body = (await request.json()) as Omit<ApplicationIdentityInput, "environment">;
    if (!body.issuer.startsWith("https://") && !body.issuer.startsWith("http://")) {
      return HttpResponse.json({ detail: "issuer: an https address of an OpenID Connect provider" }, { status: 422 });
    }
    if (body.issuer.includes("10.20.")) {
      return HttpResponse.json(
        { detail: "issuer: 10.20.0.5 is a private address; an administrator allows a provider on the internal network under Admin > Settings > Sites, in Private provider addresses" },
        { status: 422 },
      );
    }
    if (body.client_secret === "billing-api-key") {
      return HttpResponse.json(
        { detail: `client_secret: secret "billing-api-key" may not be used as a application_identity key; its allow_connections must list "application_identity"` },
        { status: 422 },
      );
    }
    const provider: ApplicationIdentityProvider = {
      environment: env, ...body, updated_by: "admin@example.com", updated_at: now(),
    };
    if (env === "prod" && id === "app-shop") {
      return HttpResponse.json(
        {
          provider, status: "awaiting_approval",
          approval: { id: "apr_idp_prod", subject_kind: "application_environment", purpose: "application_identity", kind: "application", status: "pending" },
        },
        { status: 202 },
      );
    }
    const list = (providers[id] ??= []).filter((p) => p.environment !== env);
    list.push(provider);
    providers[id] = list;
    return HttpResponse.json({ provider, status: "saved" });
  }),

  http.delete(`${BASE}/:app/environments/:env/identity`, ({ params }) => {
    const id = appOf(String(params.app));
    providers[id] = (providers[id] ?? []).filter((p) => p.environment !== String(params.env));
    delete sessions[`${id}/${String(params.env)}`];
    return HttpResponse.json({ ended: 0 });
  }),

  http.get(`${BASE}/:app/environments/:env/sessions`, ({ params }) => {
    return HttpResponse.json({ sessions: sessions[`${appOf(String(params.app))}/${String(params.env)}`] ?? [] });
  }),

  http.delete(`${BASE}/:app/environments/:env/sessions`, ({ params }) => {
    const key = `${appOf(String(params.app))}/${String(params.env)}`;
    const n = (sessions[key] ?? []).length;
    sessions[key] = [];
    return HttpResponse.json({ ended: n });
  }),

  http.delete(`${BASE}/:app/environments/:env/sessions/:id`, ({ params }) => {
    const key = `${appOf(String(params.app))}/${String(params.env)}`;
    const before = (sessions[key] ?? []).length;
    sessions[key] = (sessions[key] ?? []).filter((s) => s.id !== String(params.id));
    return HttpResponse.json({ ended: before - sessions[key].length });
  }),
];
