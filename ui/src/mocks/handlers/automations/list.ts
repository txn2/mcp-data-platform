import { http, HttpResponse } from "msw";

import type { ListedAutomation } from "@/api/automations/types";
import { addAutomation, automations, findAutomation, handlerOf, listed, mayChange, runs, signedIn, slug, startRun } from "../../data/automations/store";
import { mockSays } from "../../data/settingsStore";
import { mockList, type MockList } from "../../serverList";
import { eachOf, gone, PORTAL, problem, REFUSED } from "./shared";

// The list of automations (#3399), and what is done with one or several.

const time = (a: string | undefined, b: string | undefined) => (a ?? "9999").localeCompare(b ?? "9999");

const LIST: MockList<ListedAutomation> = {
  text: (a) => [a.display_name, a.name, a.description, a.owner, a.category, ...a.tags],
  filters: {
    show: (a) => [a.owner === signedIn() ? "yours" : undefined, a.attention ? "attention" : undefined].filter(Boolean),
    started_by: (a) => (a.library ? ["library"] : a.starts.length ? a.starts.map((s) => s.type) : ["none"]),
    owner: (a) => [a.owner],
    state: (a) => [a.state],
    project: (a) => (a.projects.length ? a.projects.map((p) => p.id) : ["none"]),
    category: (a) => [a.category],
    tag: (a) => (a.tags.length ? a.tags : [""]),
    behind_on: (a) => a.behind.map((b) => b.library),
    automation: (a) => [a.id],
    attr: () => [],
  },
  sorts: {
    name: (a, b) => a.display_name.localeCompare(b.display_name),
    owner: (a, b) => a.owner.localeCompare(b.owner),
    category: (a, b) => (a.category || "~").localeCompare(b.category || "~"),
    updated: (a, b) => a.updated_at.localeCompare(b.updated_at),
    created: (a, b) => a.created_at.localeCompare(b.created_at),
    next_run: (a, b) => time(a.next_run_at, b.next_run_at),
    last_run: (a, b) => (a.last_run?.created_at ?? "").localeCompare(b.last_run?.created_at ?? ""),
  },
  order: (a, b) => a.display_name.localeCompare(b.display_name),
  labels: { project: (id) => (id === "none" ? "No project" : (automations.flatMap((a) => listed(a).projects).find((p) => p.id === id)?.name ?? id)) },
};

/** `first=attention`: those that need attention stand before the others, whatever the order. */
function listFor(request: Request): MockList<ListedAutomation> {
  const asked = new URL(request.url).searchParams;
  if (asked.get("first") !== "attention") return LIST;
  const turn = asked.get("sort")?.startsWith("-") ? -1 : 1;
  const sorts = Object.fromEntries(
    Object.entries(LIST.sorts!).map(([name, by]) => [name, (a: ListedAutomation, b: ListedAutomation) => turn * (Number(b.attention) - Number(a.attention)) || by(a, b)]),
  );
  return { ...LIST, sorts };
}

const taken = (name: string, except?: string) => automations.some((a) => a.id !== except && (a.code === slug(name) || a.name.toLowerCase() === name.trim().toLowerCase()));
export const nameAnswer = (name: string, except?: string) => (taken(name, except) ? { available: false, reason: "An automation with this name exists. Choose another name." } : { available: true, name: slug(name) });

function actOn(action: string, id: string, args: { project?: string }): string | undefined {
  const a = findAutomation(id);
  if (!a) return "not found or no access";
  if (action === "add_to_project") {
    if (a.projects.includes(args.project!)) return "it is in this project already";
    a.projects.push(args.project!);
    return undefined;
  }
  if (action === "remove_from_project") {
    a.projects = a.projects.filter((p) => p !== args.project);
    return undefined;
  }
  if (!mayChange(a.owner)) return REFUSED;
  if (action === "delete") automations.splice(automations.indexOf(a), 1);
  else a.off = action === "disable";
  return undefined;
}

export const listHandlers = [
  http.get(`${PORTAL}/scripts/list`, ({ request }) => mockList(request, mockSays("no-automations") ? [] : automations.map(listed), listFor(request))),
  http.get(`${PORTAL}/scripts/name-available`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    return HttpResponse.json(nameAnswer(asked.get("name") ?? "", asked.get("except") ?? undefined));
  }),
  http.post(`${PORTAL}/scripts/bulk`, async ({ request }) => {
    const { action, ids, args } = (await request.json()) as { action: string; ids: string[]; args?: { project?: string } };
    return eachOf(action, ids, (id) => actOn(action, id, args ?? {}));
  }),
  http.post(`${PORTAL}/handlers/bulk`, async ({ request }) => {
    const { action, ids } = (await request.json()) as { action: string; ids: string[] };
    return eachOf(action, ids, (id) => {
      const h = handlerOf(id);
      if (!h) return "not found or no access";
      if (!mayChange(findAutomation(h.automation)!.owner)) return REFUSED;
      h.enabled = action === "enable";
      return undefined;
    });
  }),
  http.post(`${PORTAL}/scripts/runs/bulk`, async ({ request }) => {
    const { action, ids, args } = (await request.json()) as { action: string; ids: string[]; args: { note: string } };
    return eachOf(action, ids, (id) => {
      const run = runs.find((r) => r.id === id);
      if (!run) return "not found or no access";
      if (!run.can_change) return REFUSED;
      Object.assign(run, { looked_at: new Date().toISOString(), looked_by: signedIn(), note: args.note, attention: false });
      return undefined;
    });
  }),
  http.post(`${PORTAL}/scripts`, async ({ request }) => {
    const sent = (await request.json()) as { display_name: string; description?: string; start_with: string; copy_of?: string };
    const answer = nameAnswer(sent.display_name);
    if (!answer.available) return problem(400, answer.reason!);
    if (/taken-just-now/.test(slug(sent.display_name))) return problem(409, "Somebody took this name a moment ago. Choose another name.");
    const from = sent.copy_of ? findAutomation(sent.copy_of) : undefined;
    if (sent.start_with === "copy" && !from) return problem(404, "The automation to copy no longer exists.");
    const made = addAutomation({ name: sent.display_name, code: slug(sent.display_name), description: sent.description ?? "" }, from);
    return HttpResponse.json({ id: made.id, name: made.code, display_name: made.name, version: 1 }, { status: 201 });
  }),
  http.post(`${PORTAL}/scripts/:id/runs`, async ({ params, request }) => {
    const a = findAutomation(String(params.id));
    if (!a) return gone();
    if (a.cannot) return problem(409, a.cannot);
    const { params: values } = (await request.json()) as { params?: Record<string, unknown> };
    const run = startRun(a, values);
    return HttpResponse.json({ run_id: run.id, status: "running", version: a.version, message: "It is running." }, { status: 202 });
  }),
];
