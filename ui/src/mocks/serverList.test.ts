import { describe, expect, it } from "vitest";

import { mockList, mockPlace, type MockList } from "./serverList";

const things = [
  { name: "Weekly sales", tags: ["finance", "weekly"], at: new Date().toISOString() },
  { name: "Returns", tags: ["finance"], at: "2026-12-01T12:00:00" },
  { name: "Stores", tags: [], at: undefined },
];
const list: MockList<(typeof things)[number]> = { text: (t) => [t.name], filters: { tag: (t) => t.tags }, times: { when: (t) => t.at }, sorts: { name: (a, b) => a.name.localeCompare(b.name) } };
const request = (query: string) => new Request(`http://x/list?${query}`);
const ask = (query: string) =>
  mockList(request(query), things, list).json() as Promise<{
    items: { name: string }[]; total: number; all: number; filters: Record<string, { value: string; count: number }[]>;
  }>;

describe("mockList answers as the server does", () => {
  it("counts what each value of a filter would show, whatever is chosen in it", async () => {
    const got = await ask("f.tag=weekly&sort=-name");
    expect(got.items.map((i) => i.name)).toEqual(["Weekly sales"]);
    expect([got.total, got.all]).toEqual([1, 3]);
    expect(got.filters.tag).toEqual([{ value: "finance", count: 2 }, { value: "weekly", count: 1 }]);
  });
  it("finds times and days, orders and cuts into pages", async () => {
    expect((await ask("f.when=24h")).items.map((i) => i.name)).toEqual(["Weekly sales"]);
    expect((await ask("f.when=2026-12-01..2026-12-01")).items.map((i) => i.name)).toEqual(["Returns"]);
    expect((await ask("sort=-name&per_page=2&page=2")).items.map((i) => i.name)).toEqual(["Returns"]);
  });
  it("counts days of the reader and exact times without their end", async () => {
    const [now, day] = [new Date(), (back: number, ms = 0) => new Date(new Date().getFullYear(), new Date().getMonth(), new Date().getDate() - back, 0, 0, 0, ms).toISOString()];
    const rows = [{ name: "First of seven", tags: [], at: day(6) }, { name: "Eighth", tags: [], at: new Date(Date.parse(day(6)) - 1).toISOString() }];
    const names = async (at: string) => ((await mockList(request(`f.when=${at}`), rows, list).json()) as { items: { name: string }[] }).items.map((i) => i.name);
    expect(await names("7d")).toEqual(["First of seven"]);
    expect(await names(`${day(6)}..${now.toISOString()}`)).toEqual(["First of seven"]);
    expect(await names(`${rows[1]!.at}..${day(6)}`)).toEqual(["Eighth"]);
  });
  it("refuses a filter and an order the list does not have", () => {
    expect(mockList(request("f.colour=red"), things, list).status).toBe(400);
    expect(mockList(request("sort=-colour"), things, list).status).toBe(400);
  });
  it("says where one item stands, or that the list does not hold it", () => {
    const named = things.map((t) => ({ ...t, id: t.name }));
    const place = (query: string) => mockPlace(request(query), named, list as unknown as MockList<(typeof named)[number]>, "Returns");
    expect(place("sort=name")).toEqual({ previous: undefined, next: "Stores", position: 1, total: 3 });
    expect(place("f.tag=weekly")).toMatchObject({ position: 0, total: 1 });
  });
});
