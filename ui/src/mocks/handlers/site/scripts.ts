import { http, HttpResponse } from "msw";

import type { CheckStatus, ScriptCheck } from "@/api/sites/scripts";
import { ago, type MockSite } from "../../data/siteStore";
import { forSite, SITES_BASE } from "./about";

// The checks of the scripts (#3392). One release of marketing in each state.

const MISTAKES = [
  { file: "js/search.js", line: 14, column: 3, category: "error", code: "TS18047", message: "'box' is possibly 'null'." },
  { file: "js/search.js", line: 31, column: 8, category: "error", code: "TS2554", message: "Expected 2 arguments, but got 1." },
  { file: "js/map.tsx", line: 7, column: 12, category: "error", code: "TS2304", message: "Cannot find name 'zoomLevel'." },
];
const STATES: Record<number, CheckStatus> = { 41: "clean", 40: "errors", 39: "unsupported", 38: "over_limit", 37: "failed", 36: "queued", 35: "running" };
const WORDS: Partial<Record<CheckStatus, string>> = { unsupported: "tsconfig.json sets baseUrl, which TypeScript 7 no longer reads.", failed: "The npm registry did not answer." };

/** Checks that were started again, by the clock. */
const again = new Map<string, number>();

function checkOf(s: MockSite, release: number): ScriptCheck | null {
  const status = s.name === "marketing" ? STATES[release] : undefined;
  if (!status) return null;
  const since = Date.now() - (again.get(`${s.id}/${release}`) ?? 0);
  const now: CheckStatus = since < 1_500 ? "queued" : since < 4_000 ? "running" : status;
  const over = now !== "queued" && now !== "running";
  return {
    id: release, status: now, ahead: now === "queued" ? (since < 1_500 ? 0 : 3) : undefined,
    result: over ? { diagnostics: now === "errors" ? Array.from({ length: 14 }, (_, i) => MISTAKES[i % 3]!) : [], missing: now === "errors" ? ["date-fns-tz"] : [], unverifiable: [], message: WORDS[now] } : undefined,
  };
}
const view = (release: number, check: ScriptCheck | null) => ({ release, check: check && { ...check, release, environment: "dev", tsconfig: "tsconfig.json", created_at: ago(30) } });

export const siteScriptHandlers = [
  http.get(`${SITES_BASE}/:site/typechecks`, forSite("manage", (s) => {
    const checks = s.releases.flatMap((r) => checkOf(s, r.number) ?? []);
    return HttpResponse.json({ releases: Object.fromEntries(checks.map((c) => [c.id, { status: c.status, errors: c.result?.diagnostics.length ?? 0 }])) });
  })),
  http.get(`${SITES_BASE}/:site/releases/:number/typecheck`, forSite("manage", (s, _, { number }) => HttpResponse.json(view(Number(number), checkOf(s, Number(number)))))),
  http.post(`${SITES_BASE}/:site/releases/:number/typecheck`, forSite("manage", (s, _, { number }) => {
    again.set(`${s.id}/${number}`, Date.now());
    return HttpResponse.json(view(Number(number), checkOf(s, Number(number))), { status: 202 });
  })),
];
