import { delay, http, HttpResponse } from "msw";
import { afterEach, expect, it, vi } from "vitest";

import { serve } from "@/test/serve";
import { findToAdd, type FoundToAdd } from "./projectItems";

const PORTAL = "/api/v1/portal";
const row = (name: string) => ({ id: name, name });
const empty = http.get(`${PORTAL}/*`, () => HttpResponse.json({ items: [], total: 0, connections: [], sources: [] }));
const list = (path: string, items: object[], wait = 0) => http.get(`${PORTAL}${path}`, async () => {
  await delay(wait);
  return HttpResponse.json({ items, total: items.length });
});
const shown = (now: FoundToAdd) => [...now.found].filter(([, f]) => f.items.length).map(([kind]) => kind);

afterEach(() => vi.unstubAllGlobals());

it("shows each kind as it answers, after the ones that are there", async () => {
  serve(list("/sites/list", [row("shop")], 250), list("/assets/list", [row("Shop sales")]), list("/application-list", [row("shop-app")]), empty);
  const steps: FoundToAdd[] = [];
  const all = await findToAdd("p1", "shop", { admin: false, onFound: (now) => steps.push(now) });
  expect(shown(steps[0]!)).toEqual(["application", "asset"]);
  expect(steps[0]!.waiting).toEqual(["site"]);
  expect(shown(all)).toEqual(["application", "asset", "site"]);
  expect(all).toMatchObject({ waiting: [], failed: [] });
});

it("names a kind that fails, and offers the others", async () => {
  serve(http.get(`${PORTAL}/catalog/tables/list`, () => HttpResponse.json({ detail: "down" }, { status: 503 })), list("/sites/list", [row("shop")]), empty);
  const all = await findToAdd("p1", "", { admin: false });
  expect(all.failed).toEqual(["dataset"]);
  expect(shown(all)).toEqual(["site"]);
});

it("fails when nothing can be read", async () => {
  serve(http.get(`${PORTAL}/*`, () => HttpResponse.json({ detail: "down" }, { status: 503 })));
  await expect(findToAdd("p1", "", { admin: false })).rejects.toThrow("The items could not be loaded");
});

it("asks for the files alone, without waiting for them to be counted", async () => {
  const sent = serve(list("/resources/list", [row("a.csv")]), empty);
  await findToAdd("p1", "a b", { admin: false, only: ["resource", "resource_folder"] });
  expect(sent.map((s) => s.path).sort()).toEqual([`${PORTAL}/projects/p1/items/folders?q=a+b`, `${PORTAL}/resources/list?only=rows&per_page=8&q=a+b`]);
});
