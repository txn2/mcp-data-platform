import { delay, http, HttpResponse } from "msw";
import { afterEach, expect, it, vi } from "vitest";

import type { ProjectItem } from "@/api/portal/hooks/projects";
import type { Found } from "@/lib/picker";
import { serve } from "@/test/serve";
import { sayMissing, searchToAdd, type Missing } from "./toAdd";

const PORTAL = "/api/v1/portal";
const empty = http.get(`${PORTAL}/*`, () => HttpResponse.json({ items: [], total: 0, connections: [], sources: [] }));
const recent = [{ kind: "asset", id: "a1", name: "Weekly sales", facts: {} }, { kind: "resource", id: "f1", name: "stores.csv", facts: {} }] as unknown as ProjectItem[];
const start = async () => ({ recent, here: [{ kind: "site" as const, id: "shop" }] });
const names = (found: Found) => found.items.map((i) => i.name);

function ask(text: string, more: Partial<Parameters<typeof searchToAdd>[0]> = {}) {
  const steps: Found[] = [];
  const missing: Missing[] = [];
  const stop = new AbortController();
  const answer = searchToAdd({ project: "p1", admin: false, start, onMissing: (m) => missing.push(m), ...more })(text, stop.signal, (found) => steps.push(found));
  return { answer, steps, missing, stop };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("offers what was used last before any kind has answered", async () => {
  serve(http.get(`${PORTAL}/sites/list`, () => HttpResponse.json({ items: [{ name: "shop" }], total: 1 })), empty);
  const { answer, steps } = ask("");
  const all = await answer;
  expect(names(steps[0]!)).toEqual(["Weekly sales", "stores.csv"]);
  expect(names(all)).toEqual(["Weekly sales", "stores.csv", "shop"]);
  expect(all.items[2]!.reason).toBe("Already added");
});

it("offers only files and folders for a link to files", async () => {
  serve(empty);
  expect(names(await ask("", { only: ["resource", "resource_folder"] }).answer)).toEqual(["stores.csv"]);
});

it("finds without what was used last, and does not wait for it", async () => {
  serve(http.get(`${PORTAL}/assets/list`, () => HttpResponse.json({ items: [{ id: "a1", name: "Weekly sales" }], total: 12 })), empty);
  const never = () => new Promise<never>(() => {});
  const all = await ask("weekly", { start: never }).answer;
  expect(names(all)).toEqual(["Weekly sales"]);
  expect(all.total).toBe(12);
});

it("names a kind that takes long, and one that failed", async () => {
  serve(
    http.get(`${PORTAL}/sites/list`, async () => { await delay(1000); return HttpResponse.json({ items: [], total: 0 }); }),
    http.get(`${PORTAL}/prompts/list`, () => HttpResponse.json({ detail: "down" }, { status: 500 })),
    empty,
  );
  const { answer, missing } = ask("shop");
  await answer;
  expect(missing).toContainEqual({ waiting: ["site"], failed: ["prompt"] });
  expect(missing[missing.length - 1]).toEqual({ waiting: [], failed: ["prompt"] });
  expect(sayMissing({ waiting: ["site"], failed: ["prompt"] })).toBe("Still loading: Sites. Could not be loaded: Prompts. Search again to retry.");
  expect(sayMissing({ waiting: [], failed: [] })).toBeUndefined();
});

it("says nothing more once another search has begun", async () => {
  serve(empty);
  const { answer, missing, stop } = ask("shop");
  stop.abort();
  await answer.catch(() => undefined);
  expect(missing).toEqual([]);
});
