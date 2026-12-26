import { http, HttpResponse } from "msw";
import type { ProjectSecret, ProjectSecretReason } from "@/api/portal/hooks/projects";
import { mockSecrets } from "../data/secrets";
import { activeProjects, projectsWithin } from "./projects";

// A project's secrets (#3158), as internal/project/projectsecret works them
// out from the project's links: the ones the booking application stores and
// names, the one the warehouse connection sends, and the ones linked. The
// mock caller is an administrator, so every one is named. These answer the
// Project filter's questions about secrets too, and leave every other kind's
// to handlers/projects.ts.
//   GET /portal/projects/:id/secrets, GET /portal/project-counts?kind=secret, GET /portal/item-projects?kind=secret&items=

const PORTAL = "/api/v1/portal";

/** USED is the secrets each linked item brings, by the item. */
const USED: Record<string, { name: string; reason: ProjectSecretReason }[]> = {
  "application:booking": [
    { name: "app/booking/payments-key", reason: { why: "stored", text: "Stored by the application booking", application: "booking" } },
    { name: "billing_api_key", reason: { why: "variable", text: "Used as BILLING_KEY in booking/prod", application: "booking", variable: "BILLING_KEY", environment: "prod" } },
    { name: "portal_password", reason: { why: "sign_in", text: "Client secret of the sign-in for booking/prod", application: "booking", environment: "prod" } },
  ],
  "connection:warehouse": [{ name: "reporting_service_account", reason: { why: "sent", text: "Sent by connection warehouse", connection: "warehouse" } }],
};

const APP_SECRET = { application: "booking", people: 2, allow_connections: ["billing-api"], updated_at: "2026-12-14T09:12:00Z", path: "/portal/applications/booking" };

function secretOf(name: string): ProjectSecret {
  const base = { name, kind: "value" as const, allow_connections: [], allow_personas: [], reasons: [] };
  if (name.startsWith("app/")) return { ...base, ...APP_SECRET };
  const s = mockSecrets.find((m) => m.name === name);
  if (!s) return { ...base, not_stored: true };
  return {
    ...base,
    kind: s.kind,
    description: s.description,
    allow_connections: s.allow_connections,
    allow_personas: s.allow_personas,
    updated_by: s.updated_by,
    updated_at: s.updated_at,
    path: `/portal/admin/secrets/${encodeURIComponent(name)}`,
  };
}

/** secretsOf is the secrets of a project's work, its sub-projects' too with sub. */
function secretsOf(id: string, sub: boolean): ProjectSecret[] {
  const found = new Map<string, ProjectSecret>();
  for (const p of projectsWithin(id, sub)) {
    const through = p.id === id ? {} : { project: p.id, project_name: p.name };
    for (const l of p.links) {
      const brought = l.kind === "secret" ? [{ name: l.item, reason: { why: "linked" as const, text: "Linked by an administrator" } }] : (USED[`${l.kind}:${l.item}`] ?? []);
      for (const { name, reason } of brought) {
        const s = found.get(name) ?? secretOf(name);
        if (!s.reasons.some((r) => r.text === reason.text)) s.reasons = [...s.reasons, { ...reason, ...through }];
        if (l.kind === "secret" && p.id === id) s.linked = true;
        found.set(name, s);
      }
    }
  }
  return [...found.values()];
}

export const projectSecretHandlers = [
  http.get(`${PORTAL}/projects/:id/secrets`, ({ params, request }) => {
    const id = String(params.id);
    if (projectsWithin(id, false).length === 0) return HttpResponse.json({ detail: `no project "${id}" that you are on the team of` }, { status: 404 });
    return HttpResponse.json({ named: secretsOf(id, new URL(request.url).searchParams.get("include_sub_projects") === "true"), hidden: 0 });
  }),
  http.get(`${PORTAL}/project-counts`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    if (q.get("kind") !== "secret") return undefined;
    return HttpResponse.json({ counts: Object.fromEntries(activeProjects().map((id) => [id, secretsOf(id, q.get("sub") !== "0").length])) });
  }),
  http.get(`${PORTAL}/item-projects`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const many = q.get("items");
    if (q.get("kind") !== "secret" || many === null) return undefined;
    const items = many.split(",").filter(Boolean).map((name) => {
      const refs = activeProjects().flatMap((id) => (secretsOf(id, false).some((s) => s.name === name) ? [{ id, name: projectsWithin(id, false)[0]!.name }] : []));
      return [name, refs] as const;
    });
    return HttpResponse.json({ items: Object.fromEntries(items) });
  }),
];
