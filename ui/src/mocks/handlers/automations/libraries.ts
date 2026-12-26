import { http, HttpResponse } from "msw";

import type { UsedLibrary } from "@/api/automations/libraries";
import { saveSource, sourceOf } from "../../data/automations/code";
import { automations, findAutomation, type MockAutomation } from "../../data/automations/store";
import { historyOf, record, versionOf } from "../../data/automations/versions";
import { mockList } from "../../serverList";
import { changedFirst, forOne, forOwner } from "./one";
import { differs, PORTAL, problem } from "./shared";

// The libraries an automation loads, and who loads a library (#3422).

const LOAD = /^load\("(?:lib:)?([\w/-]+)@(\d+)"((?:, "\w+")+)\)/gm;
const OTHERS: Record<string, UsedLibrary[]> = {
  "au-invoice": [
    { name: "tax-tables", version: 3, line: 2, functions: ["vat"], newest: 0, problem: "missing" },
    { name: "contacts/people", vendor: "Contacts", version: 2, line: 3, functions: ["find", "same_person"], newest: 3, newer: [{ version: 3, saved_at: "2026-11-30T09:00:00Z", saved_by: "Contacts", change_summary: "It finds people by phone number too." }], problem: "not_trusted" },
    { name: "store-names", id: "au-storenames", display_name: "Names of stores", owner: "david.park@example.com", version: 7, line: 4, functions: ["name_of"], newest: 7 },
  ],
};

function loaded(a: MockAutomation): UsedLibrary[] {
  const own = [...sourceOf(a).matchAll(LOAD)].map(([text, name, version, names]) => {
    const lib = automations.find((x) => x.library && x.code === name);
    const newest = lib?.version ?? 0;
    return {
      name: name!, id: lib?.id, display_name: lib?.name, owner: lib?.owner, version: Number(version), newest,
      line: sourceOf(a).split("\n").findIndex((l) => l.startsWith(text.slice(0, 20))) + 1,
      functions: [...names!.matchAll(/"(\w+)"/g)].map((m) => m[1]!),
      newer: lib ? historyOf(lib).filter((v) => v.version > Number(version)).map(({ version: v, saved_at, saved_by, change_summary }) => ({ version: v, saved_at, saved_by, change_summary })) : [],
      ...(!lib && { problem: "missing" as const }),
    };
  });
  return [...own, ...(OTHERS[a.id] ?? [])];
}

const usersOf = (a: MockAutomation) =>
  a.id === "script-006" ? automations.filter((x) => !x.library && !x.outdated).slice(0, 18).map((x, i) => ({ id: x.id, name: x.code, display_name: x.name, owner: x.owner, version: i % 3 ? 4 : 2, older: i % 3 === 0, library: false })) : [];

export const libraryHandlers = [
  http.get(`${PORTAL}/scripts/:id/libraries`, forOne((a) => HttpResponse.json({ libraries: loaded(a), version: a.version }))),
  http.get(`${PORTAL}/scripts/:id/libraries/changes`, forOne((a, request) => {
    const asked = new URL(request.url).searchParams;
    const [name, to] = [asked.get("name")!, Number(asked.get("to"))];
    const used = loaded(a).find((l) => l.name === name);
    if (!used) return problem(404, "This automation does not load the library.");
    const lib = used.id ? findAutomation(used.id) : undefined;
    const functions = lib ? versionOf(lib, to, used.version)?.functions ?? [] : [{ name: "find", change: "changed" as const }];
    return HttpResponse.json({ name, from: used.version, to, functions: functions.map((f) => ({ ...f, used: used.functions.includes(f.name) })), fits: true });
  })),
  http.post(`${PORTAL}/scripts/:id/libraries/use`, forOwner(async (a, request) => {
    const first = changedFirst(a, request);
    if (first) return first;
    const { name, version, change_summary: summary, user_agreed: agreed } = (await request.json()) as { name: string; version: number; change_summary?: string; user_agreed?: boolean };
    if (version === 4 && !agreed) return differs();
    const source = sourceOf(a).replace(new RegExp(`(lib:${name}@)\\d+`), `$1${version}`);
    saveSource(a, source);
    record(a, ["code"], { source, change_summary: summary || `It uses version ${version} of ${name}.` });
    return HttpResponse.json({ applied: true, version: a.version, message: "Saved, and this version is what runs now." });
  })),
  http.get(`${PORTAL}/scripts/:id/used-by/list`, forOne((a, request) => {
    const users = usersOf(a);
    return mockList(request, users, { text: (u) => [u.name, u.display_name, u.owner], filters: { show: (u) => (u.older ? ["older"] : []) } }, { line: `load("lib:${a.code}@${a.version}", "week_of", "month_of", "is_holiday")`, libraries: 1 });
  })),
];
