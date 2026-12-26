import { http, HttpResponse } from "msw";

import type { FormQuestions } from "@/api/automations/code";
import { asks, checkedOf, differencesFor, refusalsFor, resultsOf, triedOf } from "../../data/automations/checks";
import { saveSource, sourceOf } from "../../data/automations/code";
import { historyOf, record } from "../../data/automations/versions";
import { changedFirst, forOne, forOwner } from "./one";
import { PORTAL, problem } from "./shared";

// Checking, trying and saving code, and its tests (#3406).

const TRIES = "too many draft runs are already executing; try again in a moment";
const refusedCode = (source: string) => {
  const refusals = refusalsFor(source);
  return refusals.length > 0 ? problem(400, "the source does not pass the authoring gates, so it was not saved", { refusals }) : undefined;
};
const sentSource = async (request: Request, saved: string) => {
  const sent = (await request.json()) as { source?: string; values?: Record<string, unknown>; allow_writes?: boolean };
  return { ...sent, source: sent.source ?? saved };
};

const QUESTIONS: FormQuestions = {
  fields: [
    { name: "store", label: "Store", type: "single_choice", required: true, choices: ["North", "South", "Harbor", "Airport", "Old Town"].map((value) => ({ value })) },
    { name: "day", label: "Day", type: "date", required: true },
    { name: "closes_at", label: "Closes at", help: "Such as 14:00.", type: "text", max_length: 20 },
    { name: "reason", label: "Why does the store close early?", type: "long_text", max_length: 200 },
    { name: "bank", label: "Bank account", type: "text", sensitive: true },
  ],
  values: { store: "North", day: "2026-12-24", closes_at: "14:00", reason: "Christmas Eve." },
  enter: ["bank"],
};

/** Somebody else saves while the page is open, once. */
const overtaken = new Set<string>();

export const codeHandlers = [
  http.post(`${PORTAL}/scripts/:id/validate`, forOwner(async (a, request) => HttpResponse.json(checkedOf(a, (await sentSource(request, sourceOf(a))).source)))),
  http.post(`${PORTAL}/scripts/:id/dry-run`, forOwner(async (a, request) => {
    const { source, allow_writes: writes = false } = await sentSource(request, sourceOf(a));
    if (asks(source, "four tries")) return problem(503, TRIES);
    return refusedCode(/# mock/.test(source) ? "def test_x():\n    pass" : source) ?? HttpResponse.json(triedOf(source, writes));
  })),
  http.post(`${PORTAL}/scripts/:id/form-try/questions`, forOwner(() => HttpResponse.json(QUESTIONS))),
  http.post(`${PORTAL}/scripts/:id/form-try`, forOwner(async (a, request) => {
    const { source, values = {}, allow_writes: writes = false } = await sentSource(request, sourceOf(a));
    if (String(values.closes_at ?? "") < "17:00" && !values.reason) return HttpResponse.json({ accepted: false, errors: { reason: "Say why the store closes early." } });
    const run = { ...triedOf(source, writes), recording: undefined };
    return HttpResponse.json(run.status === "succeeded" ? { accepted: true, confirmation: "Thank you. The hours are saved.", run } : { accepted: false, run });
  })),
  http.put(`${PORTAL}/scripts/:id/source`, forOwner(async (a, request) => {
    const { source, change_summary: summary, user_agreed: agreed } = (await request.json()) as { source: string; change_summary?: string; user_agreed?: boolean };
    if (asks(source, "newer") && !overtaken.has(a.id)) {
      overtaken.add(a.id);
      const theirs = `${sourceOf(a)}# Checked on Monday.\n`;
      saveSource(a, theirs);
      record(a, ["code"], { source: theirs, saved_by: "marcus.johnson@example.com", change_summary: "Checked." });
    }
    const first = changedFirst(a, request) ?? refusedCode(source);
    if (first) return first;
    const differences = differencesFor(a, source);
    if (differences && !agreed) return problem(409, "this version changes what the automation does, so it was not saved", { type: "urn:mcp-data-platform:problem:behavior_change", differences });
    saveSource(a, source);
    record(a, ["code"], { source, change_summary: summary });
    const shared = asks(source, "copy") ? [{ function: "net", library: "store-rules", version: 4, library_function: "net", load: 'load("lib:store-rules@4", "net")' }] : undefined;
    return HttpResponse.json({ applied: true, version: a.version, shared_code: shared, shared_code_count: shared?.length, ...(asks(source, "waits") && { handler_approval: { approved: false, version: a.version, running_version: a.version - 2, request: "apr_waits", unapproved: [{ version: a.version - 1, by: "marcus.johnson@example.com" }] } }) });
  })),
  http.get(`${PORTAL}/scripts/:id/tests`, forOne((a) => {
    const [now] = historyOf(a);
    if (a.id === "au-late") return HttpResponse.json({ version: a.version, saved_at: now!.saved_at, kept: false, passed: 0, failed: 0, percent: 0, needed: 80 });
    return HttpResponse.json(resultsOf(sourceOf(a), a.version, now!.saved_at));
  })),
  http.post(`${PORTAL}/scripts/:id/tests`, forOwner(async (a, request) => {
    const { source } = await sentSource(request, sourceOf(a));
    const mistakes = refusalsFor(source).find((r) => r.why === "mistakes" || r.why === "no_code");
    return HttpResponse.json(mistakes ? { version: a.version, kept: true, passed: 0, failed: 0, percent: 0, needed: 80, not_run: `The code has a mistake on line ${mistakes.items?.[0]?.line ?? 1}. Correct it first.` } : resultsOf(source, a.version));
  })),
];
