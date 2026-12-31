import { http, HttpResponse } from "msw";

import type { FullAutomation, Overview } from "@/api/automations/one";
import { asksOf, CONNECTIONS, USED } from "../../data/automations/asks";
import { sourceOf } from "../../data/automations/code";
import { automations, findAutomation, mayChange, runs, type MockAutomation } from "../../data/automations/store";
import { historyOf, record } from "../../data/automations/versions";
import { ago, isAnalyst } from "../../data/projectStore";
import { FORMS, fullHandler } from "./handling";
import { gone, PORTAL, problem, REFUSED } from "./shared";

// One automation: what it is, how it stands, and its names (#3405, #3407, #3419).

type Params = Record<string, unknown>;

/** Runs for an automation that is there. The routes of other pages answer the rest. */
export const forOne = (act: (a: MockAutomation, request: Request, params: Params) => Promise<Response> | Response) => ({ params, request }: { params: Params; request: Request }) => {
  const a = findAutomation(String(params.id));
  return a ? act(a, request, params) : gone();
};

/** The same, for its owner and administrators. */
export const forOwner = (act: Parameters<typeof forOne>[0], status = 403) => forOne((a, request, params) => (mayChange(a.owner) ? act(a, request, params) : status === 404 ? gone() : problem(403, REFUSED)));

/** Somebody saved first: refused, unless the page read this version. */
export function changedFirst(a: MockAutomation, request: Request): Response | undefined {
  const based = request.headers.get("If-Match")?.replace(/"/g, "");
  if (!based || based === String(a.version)) return undefined;
  return problem(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: historyOf(a)[0]!.saved_by, changed_at: a.updated_at });
}

const EXCLUSIVE = new Map<string, "off" | "refuse" | "queue">();

function full(a: MockAutomation): FullAutomation {
  return {
    owned: mayChange(a.owner),
    source: sourceOf(a),
    contract: {
      id: a.id,
      name: a.code,
      display_name: a.name,
      description: a.description,
      owner_email: a.owner,
      version: a.version,
      enabled: !a.off,
      library: Boolean(a.library),
      category: a.category,
      tags: a.tags,
      params: asksOf(a.id),
      exclusive: EXCLUSIVE.get(a.id) ?? "off",
      state: a.id === "au-longword" ? undefined : { reads_state: a.id !== "au-stock", saves_state: a.id !== "au-stock", revision: 41, updated_at: a.updated_at },
      status: "approved",
    },
  };
}

const FILES: Overview["files"] = [
  { id: "ast-001", kind: "asset", name: "weekly-sales.csv", content_type: "text/csv", version: 41, written_at: ago(1990), created: true },
  { id: "ast-002", kind: "asset", name: "Weekly sales by store", content_type: "text/html", version: 41, written_at: ago(1990), created: true },
  { id: "res-prices", kind: "resource", name: "store-totals.xlsx", content_type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", written_at: ago(12_100) },
];

function overview(a: MockAutomation): Overview {
  const own = runs.filter((r) => r.automation.id === a.id && !["skipped", "queued", "running"].includes(r.result));
  const failed = own.findIndex((r) => r.result !== "failed");
  const took = own.flatMap((r) => r.duration_ms ?? []).sort((x, y) => x - y);
  const uses = automations.filter((x) => x.behind);
  const writes = own.some((r) => r.files);
  return {
    failed_in_row: a.id === "au-questions" ? 3 : failed < 0 ? own.length : failed,
    last_worked_at: own.find((r) => r.result === "done")?.finished_at,
    usual_ms: took[Math.floor(took.length / 2)],
    connections: a.library ? [] : [{ name: "warehouse", kind: "trino", description: "Sales and stock of all stores", ...(a.id === "au-stock" && { problem: "no_access" as const }) }],
    more_connections: a.id === "au-late",
    ...(mayChange(a.owner) && { files: writes ? FILES : [], file_count: writes ? 9 : 0, owner_signed_in_at: ago(300) }),
    owner_known: !a.owner.startsWith("former"),
    used_by: a.library ? uses.length + 2 : 0,
    behind: a.library ? uses.length : 0,
  };
}

const NOT_OWN = (what: string) => `an administrator adds ${what}: it runs with an administrator's authority on other people's calls`;
/** What only an administrator adds. */
const FOR_ADMINISTRATORS: Record<string, (a: MockAutomation) => string | undefined> = {
  endpoint: (a) => (FORMS.includes(a.id) ? undefined : "An administrator adds an endpoint to a script that is not a form."),
  policy: () => NOT_OWN("a policy"),
  transform: () => NOT_OWN("a transform"),
  watch: () => NOT_OWN("a watch"),
};

const nameProblem = (a: MockAutomation, code: string) =>
  !/^[a-z0-9-]+$/.test(code) ? "Use small letters, numbers and hyphens." : automations.some((x) => x !== a && x.code === code) ? `Another automation is called ${code}. Choose another name.` : undefined;

function renamed(a: MockAutomation, to: string) {
  return {
    script: a.code,
    to,
    loaders: a.library ? automations.filter((x) => x.behind).map((x) => ({ name: x.code, display_name: x.name })) : [],
    outputs: 9,
    stays: ["Its versions, runs, memory and access.", "Its schedules, webhooks and endpoints, at the same addresses."],
    changes: [`Assistants and code find it under ${to}, and no longer under ${a.code}.`, "New runs are listed under the new name. Earlier runs keep the old one."],
    unchanged: [`Descriptions, prompts and code that mention ${a.code} are not changed.`],
    waits_on_person: false,
    problem: a.library ? "Automations load this library by its name in code. Change them first." : nameProblem(a, to),
  };
}

export const oneHandlers = [
  http.get(`${PORTAL}/scripts/:id/overview`, forOne((a) => HttpResponse.json(overview(a)))),
  http.get(`${PORTAL}/scripts/:id/used-values`, forOne((a) => HttpResponse.json({ values: USED[a.id] ?? {} }))),
  http.get(`${PORTAL}/scripts/:id/connections`, forOne(() => HttpResponse.json(isAnalyst() ? { data: [], note: "No connection to choose. An administrator can give you access to one." } : { data: CONNECTIONS }))),
  http.get(`${PORTAL}/scripts/:id/handlers`, forOwner((a) => HttpResponse.json({
    handlers: a.handlers.map((h) => fullHandler(a, h)),
    add: ["schedule", "endpoint", "webhook", "data", "project", "policy", "transform", "watch"].map((kind) => {
      const full = a.handlers.filter((h) => h.type === kind).length >= 20;
      const reason = a.library ? "A library is loaded by automations and never starts." : full ? `this script already holds 20 ${kind} handlers, the most a script may` : isAnalyst() ? FOR_ADMINISTRATORS[kind]?.(a) : undefined;
      return { kind, allowed: !reason, reason };
    }),
    asks_approval: a.id === "au-prices" ? "yes" : a.id === "au-late" ? "library" : "no",
    endpoint: { name: a.code, is_form: FORMS.includes(a.id), runs_version: a.released ?? a.version, ...(a.id === "au-late" || a.id === "au-refunds" ? { page_address: `https://store.apps.example.com/endpoints/${a.code}` } : { page_problem: "the script is not a part of an application" }), form_connections: a.id === "script-004" ? [] : ["store-database", "warehouse"] },
    sources: ["store-system", "supplier-prices"],
    max_per_kind: 20,
    environments: a.id === "au-late" || a.id === "au-refunds" ? ["development", "production"] : [],
  }), 404)),
  http.get(`${PORTAL}/scripts/:id/rename`, forOwner((a, request) => HttpResponse.json(renamed(a, new URL(request.url).searchParams.get("to") ?? "")))),
  http.put(`${PORTAL}/scripts/:id/names`, forOwner(async (a, request) => {
    const first = changedFirst(a, request);
    if (first) return first;
    const { display_name: name, name: code } = (await request.json()) as { display_name: string; name: string };
    const wrong = code !== a.code && nameProblem(a, code);
    if (wrong) return problem(422, wrong);
    Object.assign(a, { name, code });
    record(a, ["name"]);
    return HttpResponse.json({ display_name: name, name: code, version: a.version, outputs: 9 });
  })),
  http.put(`${PORTAL}/scripts/:id/metadata`, forOwner(async (a, request) => {
    const first = changedFirst(a, request);
    if (first) return first;
    const { display_name: name, ...facts } = (await request.json()) as { display_name?: string; description?: string; category?: string; tags?: string[] };
    const changed = ([["name", name], ["description", facts.description], ["category", facts.category], ["tags", facts.tags]] as const).filter(([k, v]) => v !== undefined && JSON.stringify(v) !== JSON.stringify(a[k])).map(([k]) => k);
    Object.assign(a, facts, name && { name });
    record(a, changed);
    return HttpResponse.json({ version: a.version, message: "Saved. This changes what the script says about itself and not what it does." });
  })),
  http.put(`${PORTAL}/scripts/:id/exclusive`, forOwner(async (a, request) => {
    const { exclusive } = (await request.json()) as { exclusive: "off" | "refuse" | "queue" };
    if (exclusive !== "off" && runs.filter((r) => r.automation.id === a.id && r.result === "running").length > 1) return problem(409, "Two runs are open. Wait until one of them has ended.");
    EXCLUSIVE.set(a.id, exclusive);
    return HttpResponse.json({ exclusive, message: "Saved." });
  })),
  ...([["enable", false], ["disable", true]] as const).map(([word, off]) => http.post(`${PORTAL}/scripts/:id/${word}`, forOwner((a) => {
    a.off = off;
    return HttpResponse.json({ enabled: !off, version: a.version, message: "Saved." });
  }))),
  http.delete(`${PORTAL}/scripts/:id`, forOwner((a) => {
    if (a.library && automations.some((x) => x.behind)) return problem(409, "Automations load this library, so it cannot be deleted.");
    automations.splice(automations.indexOf(a), 1);
    return HttpResponse.json({ deleted: a.id });
  })),
  http.get(`${PORTAL}/scripts/:id`, forOne((a) => HttpResponse.json(full(a)))),
];

