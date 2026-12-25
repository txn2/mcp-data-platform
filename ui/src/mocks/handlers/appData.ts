import { http, HttpResponse } from "msw";

import type { AppSecret, UsableSecret } from "@/api/applications/secrets";
import type { SignedIn, SignInService } from "@/api/applications/signIn";
import type { Values } from "@/api/applications/variables";
import { appData, GONE, type MockVariable } from "../data/appData";
import { ago, ME, type MockApp } from "../data/apps";
import { mockStored } from "../data/secrets";
import { mockList, type MockList } from "../serverList";
import { problem, stale } from "./answers";
import { BASE, forApp, signedInAsAdmin } from "./apps";

// What an application keeps: its variables, what people entered in it, and how
// people without an account sign in to it.

const nameOf = (app: MockApp) => app.application.name;
const variablesOf = (app: MockApp): MockVariable[] => (appData.variables[nameOf(app)] ??= []);
const secretsIn = (value: string) => [...value.matchAll(/\{\{secret:([^}]+)\}\}/g)].map((m) => ({ name: m[1]!, exists: !GONE.includes(m[1]!) }));
const answerVariables = (app: MockApp) => HttpResponse.json({
  variables: [...variablesOf(app)].sort((a, b) => a.name.localeCompare(b.name)).map((v) => ({
    name: v.name, version: `${v.name}-${v.version}`, read_by: v.readBy,
    values: Object.entries(v.values).map(([environment, value]) => ({ environment, value, secrets: secretsIn(value), updated_by: ME, updated_at: v.at })),
  })),
});

const SECRETS: MockList<AppSecret> = {
  text: (s) => [s.secret, s.person, s.person.split("@")[0]!.replace(".", " ")],
  filters: { for: (s) => [s.person ? "person" : "everyone"], person: (s) => (s.person ? [s.person] : []) },
  times: { entered: (s) => s.set_at },
  sorts: { name: (a, b) => a.secret.localeCompare(b.secret), entered: (a, b) => a.set_at.localeCompare(b.set_at) },
  order: (a, b) => a.secret.localeCompare(b.secret),
  id: (s) => `${s.secret}:${s.person}`,
};
const USABLE: MockList<UsableSecret> = {
  text: (s) => [s.name], filters: { connection: (s) => s.connections ?? [] }, times: {}, sorts: { name: (a, b) => a.name.localeCompare(b.name) }, order: (a, b) => a.name.localeCompare(b.name), id: (s) => s.name,
};
/** An owner may use what an administrator let their persona use; an administrator every one. */
const usable = (admin: boolean) =>
  mockStored().filter((s) => admin || !s.allow_personas?.length).map((s): UsableSecret => ({ name: s.name, kind: s.kind, placeholder: `{{${s.kind === "totp" ? "totp" : "secret"}:${s.name}}}`, connections: s.allow_connections, waiting: Boolean(s.waiting) }));

const panelOf = (app: MockApp) => {
  const names = (appData.secretConnections[nameOf(app)] ??= []);
  return { prefix: `app/${nameOf(app)}/`, version: `con-${names.join(",")}`, connections: names.map((name) => ({ name, available: !name.startsWith("old-") })) };
};

/** Of the sign-in service of one environment. */
const versionOf = (service?: SignInService) => `sign-in-${service ? [service.issuer, service.client_id, service.client_secret, service.session_seconds, service.idle_seconds].join("/") : "none"}`;

const SIGNED_IN: MockList<SignedIn> = {
  text: (p) => [p.name, p.email, p.subject],
  times: { active: (p) => p.last_seen_at, signed_in: (p) => p.created_at },
  sorts: { name: (a, b) => a.name.localeCompare(b.name), active: (a, b) => a.last_seen_at.localeCompare(b.last_seen_at), signed_in: (a, b) => a.created_at.localeCompare(b.created_at) },
  order: (a, b) => b.last_seen_at.localeCompare(a.last_seen_at),
};
const place = (app: MockApp, env: unknown) => `${nameOf(app)}/${String(env)}`;
const ENV = `${BASE}/:app/environments/:env`;
const waitsForPerson = (app: MockApp, env: string) => !signedInAsAdmin() && app.application.environments.find((e) => e.name === env)?.who_may_release === "people";

export const appDataHandlers = [
  http.get(`${BASE}/:app/variables/list`, forApp("owner", answerVariables)),
  http.put(`${BASE}/:app/variables/:name/values`, forApp("owner", async (app, request, { name }) => {
    const { values, new: fresh } = (await request.json()) as { values: Values; new?: boolean };
    const old = variablesOf(app).find((v) => v.name === name);
    if (fresh && old) return problem(409, "A colleague added a variable with this name a moment ago.");
    const refused = old && stale(request, `${name}-${old.version}`, "david.park@example.com");
    if (refused) return refused;
    if (old) Object.assign(old, { values, version: old.version + 1, at: ago(0) });
    else variablesOf(app).push({ name: name!, values, readBy: [], version: 1, at: ago(0) });
    return answerVariables(app);
  })),
  http.delete(`${BASE}/:app/variables/:name/values`, forApp("owner", (app, _request, { name }) => {
    appData.variables[nameOf(app)] = variablesOf(app).filter((v) => v.name !== name);
    return answerVariables(app);
  })),

  http.get(`${BASE}/:app/secrets/list`, forApp("owner", (app, request) => mockList(request, appData.secrets[nameOf(app)] ?? [], SECRETS, panelOf(app)))),
  http.get(`${BASE}/:app/secrets/usable`, forApp("owner", (_app, request) => mockList(request, usable(signedInAsAdmin()), USABLE))),
  http.delete(`${BASE}/:app/secrets/:secret`, forApp("owner", (app, request, { secret }) => {
    const person = new URL(request.url).searchParams.get("person") ?? "";
    appData.secrets[nameOf(app)] = (appData.secrets[nameOf(app)] ?? []).filter((s) => s.secret !== secret || s.person !== person);
    return HttpResponse.json(panelOf(app));
  })),
  http.put(`${BASE}/:app/secret-connections`, forApp("owner", async (app, request) => {
    const refused = stale(request, panelOf(app).version, "david.park@example.com");
    if (refused) return refused;
    appData.secretConnections[nameOf(app)] = ((await request.json()) as { connections: string[] }).connections;
    return HttpResponse.json(panelOf(app));
  })),

  http.get(`${BASE}/:app/identity`, forApp("owner", (app) => {
    const envs = app.application.environments.map((e) => e.name).filter((e) => appData.services[place(app, e)]);
    return HttpResponse.json({ identity_providers: envs.map((environment) => ({ environment, ...appData.services[place(app, environment)] })), sessions: Object.fromEntries(envs.map((e) => [e, (appData.signedIn[place(app, e)] ?? []).length])) });
  })),
  http.get(`${ENV}/sign-in`, forApp("owner", (app, _request, { env }) => {
    const hosts = [...new Set((app.endpoints[env!] ?? []).flatMap((x) => x.urls.map((u) => new URL(u).origin)))];
    return HttpResponse.json({
      callbacks: hosts.map((h) => `${h}/_auth/app/callback`), secrets: ["shop-dev-oidc", "partner-sign-in", "stock-count-oidc"], version: versionOf(appData.services[place(app, env)]), approval: appData.waiting[place(app, env)] ?? null,
      signed_in: (appData.signedIn[place(app, env)] ?? []).length, may_check: signedInAsAdmin(),
    });
  })),
  http.post(`${ENV}/sign-in/check-address`, forApp("admin", async (_app, request) => {
    const { issuer } = (await request.json()) as SignInService;
    const host = new URL(issuer).host;
    return HttpResponse.json(host.startsWith("nowhere") ? { outcome: "no_answer", host, detail: "No sign-in service answers at this address." } : { outcome: "found", host });
  })),
  http.post(`${ENV}/sign-in/test`, forApp("admin", async (app, request) => {
    const { issuer, client_secret = "", typed_secret = "" } = (await request.json()) as Partial<SignInService> & { typed_secret?: string };
    const saved = app.application.environments.some((e) => appData.services[place(app, e.name)]?.issuer === issuer);
    if (!typed_secret && !saved) return HttpResponse.json({ outcome: "not_saved", detail: "A stored secret is sent only to a sign-in service that is saved for this application. Save the settings first, or type the secret to test it." });
    return HttpResponse.json((typed_secret || client_secret).startsWith("partner") ? { outcome: "refused", detail: "The sign-in service refused the client secret." } : { outcome: "works" });
  })),
  http.put(`${ENV}/identity`, forApp("owner", async (app, request, { env }) => {
    const refused = stale(request, versionOf(appData.services[place(app, env)]), "david.park@example.com");
    if (refused) return refused;
    const provider = (await request.json()) as SignInService;
    if (waitsForPerson(app, env!)) {
      const approval = { id: `apr-sign-in-${env}`, by: ME, at: ago(0) };
      appData.waiting[place(app, env)] = approval;
      return HttpResponse.json({ status: "awaiting_approval", provider, approval }, { status: 202 });
    }
    appData.services[place(app, env)] = provider;
    return HttpResponse.json({ status: "saved", provider: { ...provider, version: versionOf(provider) } });
  })),
  http.delete(`${ENV}/identity`, forApp("owner", (app, _request, { env }) => {
    const ended = (appData.signedIn[place(app, env)] ?? []).length;
    delete appData.services[place(app, env)];
    delete appData.signedIn[place(app, env)];
    return HttpResponse.json({ ended });
  })),
  http.get(`${ENV}/sessions/list`, forApp("owner", (app, request, { env }) => mockList(request, appData.signedIn[place(app, env)] ?? [], SIGNED_IN))),
  http.delete(`${ENV}/sessions/:id`, forApp("owner", (app, _request, { env, id }) => {
    appData.signedIn[place(app, env)] = (appData.signedIn[place(app, env)] ?? []).filter((p) => p.id !== id);
    return HttpResponse.json({ ended: 1 });
  })),
  http.delete(`${ENV}/sessions`, forApp("owner", (app, _request, { env }) => {
    const ended = (appData.signedIn[place(app, env)] ?? []).length;
    appData.signedIn[place(app, env)] = [];
    return HttpResponse.json({ ended });
  })),
];
