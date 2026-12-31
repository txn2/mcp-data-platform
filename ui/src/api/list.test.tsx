import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { http, HttpResponse } from "msw";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useAddress } from "@/components/layout/address";
import { EMPTY_LIST } from "@/lib/list";
import type { Findable } from "@/lib/listSearch";
import { useListAddress } from "@/lib/useListAddress";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { mockList, mockPlace, type MockList } from "@/mocks/serverList";
import { serve } from "@/test/serve";
import { pageOf, useListItem, useServerList, type ListPlace } from "./list";

interface Site { id: string; name: string; by: string; at: string }

const list: MockList<Site> = {
  text: (s) => [s.name],
  filters: { by: (s) => [s.by], open: (s) => [s.name.length > 6 ? "" : "yes"] },
  times: { at: (s) => s.at },
  sorts: { name: (a, b) => a.name.localeCompare(b.name) },
};
let sites: Site[] = [];
const make = (n: number): Site[] => Array.from({ length: n }, (_, i) => ({ id: `${i + 1}`, name: `Site ${i + 1}`, by: i % 2 ? "" : "sarah.chen@example.com", at: new Date().toISOString() }));

const handlers = [
  http.get("/api/v1/portal/sites/list", ({ request }) => mockList(request, sites, list)),
  http.get("/api/v1/portal/sites/:id", ({ request, params }) => {
    const one = sites.find((s) => s.id === params.id);
    return one ? HttpResponse.json({ ...one, place: mockPlace(request, sites, list, one.id) }) : HttpResponse.json({ detail: "not there" }, { status: 404 });
  }),
  ...sharedHandlers,
];

beforeEach(() => { sites = make(5); });
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function shown(search = "", options: { grows?: boolean; base?: string; countsApart?: boolean; found?: (s: Site) => Findable } = {}) {
  window.history.replaceState(null, "", `/portal/sites${search}`);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  return renderHook(() => {
    const { currentPath, navigate } = useAddress();
    const [state, onState, open] = useListAddress(currentPath, navigate);
    const all = useServerList<Site>({ queryKey: ["sites"], path: "/sites/list", state, perPage: 2, people: ["by"], ...options });
    const one = useListItem<Site & { place: ListPlace }, Site>({ queryKey: ["sites"], path: "/sites", state, open, list: all });
    return { all, one, onState, state, open };
  }, { wrapper }).result;
}

it("gives a list page its rows, its counts and its choices by name", async () => {
  serve(...handlers);
  const page = shown();
  expect(page.current.all.load).toBe("loading");
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  expect(page.current.all).toMatchObject({ total: 5, all: 5, perPage: 2, load: undefined });
  await waitFor(() => expect(page.current.all.choices("by").map((c) => c.label)).toEqual(["Sarah Chen", "Unknown"]));
  expect(page.current.all.nameOf("someone@example.com")).toBe("someone@example.com");
  expect(page.current.all.choices("at").map((c) => c.label)).toEqual(["Last hour", "Last 24 hours", "Last 7 days"]);
  expect(page.current.all.choices("open", (v) => (v === "yes" ? "Open" : undefined))[0]!.label).toBe("Open");
});

it("tells a list that did not load from a link that asks for what the list does not have", async () => {
  serve(...handlers);
  const refused = shown("?sort=colour");
  await waitFor(() => expect(refused.current.all.load).toBe("refused"));
  expect(refused.current.all.tooMuch).toBeUndefined();
  serve(http.get("/api/v1/portal/sites/list", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
  const failed = shown("?q=x");
  await waitFor(() => expect(failed.current.all.load).toBe("failed"));
});

it("passes on what the server says when reading takes too long, by its code and not by its words", async () => {
  const detail = "Reading that many sites takes too long.";
  serve(http.get("/api/v1/portal/sites/list", () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:too-much-to-read", detail }, { status: 400 })));
  const page = shown("?q=x");
  await waitFor(() => expect(page.current.all).toMatchObject({ load: "refused", tooMuch: detail }));
});

it("counts rows that arrive, and shows them when they are asked for", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  serve(...handlers);
  const page = shown("", { grows: true });
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  sites = [{ ...sites[0]!, id: "new", name: "Newest" }, ...sites];
  await act(() => vi.advanceTimersByTimeAsync(61_000));
  await waitFor(() => expect(page.current.all.fresh.count).toBe(1));
  expect(page.current.all.rows[0]!.id).toBe("1");
  act(() => page.current.all.fresh.onShow());
  await waitFor(() => expect(page.current.all.rows[0]!.id).toBe("new"));
  expect(page.current.all.fresh.count).toBe(0);
});

it("goes through the rows of every page, and knows the place before the server says it", async () => {
  serve(...handlers);
  const page = shown("?page=1&open=2");
  await waitFor(() => expect(page.current.one.item?.name).toBe("Site 2"));
  expect(page.current.one.steps).toMatchObject({ at: 1, total: 5 });
  act(() => page.current.one.steps!.onStep(1));
  // The next page has not come yet.
  expect(page.current.one.load).toBe("loading");
  expect(page.current.one.steps).toMatchObject({ at: 2, total: 5 });
  expect(page.current.state.page).toBe(2);
  await waitFor(() => expect(page.current.one.item?.name).toBe("Site 3"));
  act(() => page.current.one.steps!.onStep(-1));
  await waitFor(() => expect(page.current.one.item?.name).toBe("Site 2"));
  expect(page.current.state.page).toBe(1);
});

it("takes a step past the last row of a page that was asked for before the server said where it leads", async () => {
  serve(...handlers);
  const page = shown("?page=1");
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  act(() => page.current.open.onOpen("2"));
  expect(page.current.one.load).toBe("loading");
  act(() => page.current.one.steps!.onStep(1));
  expect(page.current.open.id).toBe("2");
  await waitFor(() => expect(page.current.one.item?.name).toBe("Site 3"));
  expect(page.current.state.page).toBe(2);
});

it("shows a row that the list does not hold, without a way through it", async () => {
  serve(...handlers);
  const page = shown("?q=zebra&open=2");
  await waitFor(() => expect(page.current.one.item?.name).toBe("Site 2"));
  expect(page.current.one.steps).toBeUndefined();
});

it("tells a row that is gone from one that did not load", async () => {
  serve(...handlers);
  const gone = shown("?open=99");
  await waitFor(() => expect(gone.current.one.load).toBe("gone"));
  serve(http.get("/api/v1/portal/sites/1", () => HttpResponse.json({ detail: "no" }, { status: 500 })), ...handlers);
  const failed = shown("?open=1");
  await waitFor(() => expect(failed.current.one.load).toBe("failed"));
});

it("finds the page a position stands on", () => {
  expect([pageOf(1), pageOf(50), pageOf(51), pageOf(3, 2), pageOf(0)]).toEqual([1, 1, 2, 2, 1]);
});

it("takes the rows from where the server puts them, each by the name in its address", async () => {
  type Named = { name: string; id: string };
  const named: MockList<{ name: string }> = { text: (s) => [s.name], rows: "keys", id: (s) => s.name };
  const keys = ["a", "b", "c"].map((name) => ({ name }));
  serve(
    http.get("/api/v1/portal/keys/list", ({ request }) => mockList(request, keys, named)),
    http.get("/api/v1/portal/keys/:name", ({ request, params }) => HttpResponse.json({ name: params.name, place: mockPlace(request, keys, named, String(params.name)) })),
  );
  window.history.replaceState(null, "", "/portal/keys?open=b");
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const { result } = renderHook(() => {
    const { currentPath, navigate } = useAddress();
    const [state, , open] = useListAddress(currentPath, navigate);
    const all = useServerList<Named>({ queryKey: ["keys"], path: "/keys/list", rows: { in: "keys", id: (k) => k.name }, state });
    return { all, one: useListItem<Named & { place: ListPlace }, Named>({ queryKey: ["keys"], path: "/keys", state, open, list: all }) };
  }, { wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider> });
  await waitFor(() => expect(result.current.all.rows.map((r) => r.id)).toEqual(["a", "b", "c"]));
  await waitFor(() => expect(result.current.one.steps).toMatchObject({ at: 1, total: 3 }));
});

it("asks again for as long as its answer says that something is being read", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  let reading = 1;
  const sent = serve(http.get("/api/v1/portal/sites/list", () => HttpResponse.json({ items: [], total: 0, all: 0, page: 1, per_page: 2, filters: {}, reading })), ...sharedHandlers);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  renderHook(() => useServerList<Site, { reading: number }>({ queryKey: ["sites"], path: "/sites/list", state: EMPTY_LIST, refetchInterval: (a) => (a && a.reading > 0 ? 1000 : false) }), {
    wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  });
  await waitFor(() => expect(sent).toHaveLength(1));
  await act(() => vi.advanceTimersByTimeAsync(1100));
  await waitFor(() => expect(sent).toHaveLength(2));
  reading = 0;
  await act(() => vi.advanceTimersByTimeAsync(1100));
  await waitFor(() => expect(sent).toHaveLength(3));
  await act(() => vi.advanceTimersByTimeAsync(5000));
  expect(sent).toHaveLength(3);
});

it("names a time that only a link asks for", async () => {
  serve(...handlers);
  const page = shown("?f.at=90d");
  await waitFor(() => expect(page.current.all.load).toBeUndefined());
  expect(page.current.all.choices("at").map((c) => c.label)).toEqual(["Last hour", "Last 24 hours", "Last 7 days", "Last 90 days"]);
});

it("reads one row at a route of its own", async () => {
  const sent = serve(http.get("/api/v1/portal/sites/:id/page", ({ params }) => HttpResponse.json({ id: params.id, name: "Site 1", place: { position: 1, total: 1 } })), ...handlers);
  window.history.replaceState(null, "", "/portal/sites?open=1");
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const { result } = renderHook(() => {
    const { currentPath, navigate } = useAddress();
    const [state, , open] = useListAddress(currentPath, navigate);
    return useListItem<Site & { place: ListPlace }, Site>({ queryKey: ["sites"], path: "/sites", under: "/page", state, open, list: { rows: [], total: 0 } });
  }, { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
  await waitFor(() => expect(result.current.item?.name).toBe("Site 1"));
  expect(sent[0]!.path).toContain("/sites/1/page");
});

it("reads a list that lies outside the portal's own routes", async () => {
  const sent = serve(http.get("/api/v1/sites/list", ({ request }) => mockList(request, sites, list)), ...handlers);
  const page = shown("", { base: "/api/v1" });
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  expect(sent[0]!.path).toMatch(/^\/api\/v1\/sites\/list/);
});

it("names a person by their address, and says when nobody is recorded", async () => {
  serve(...handlers);
  const { nameOf } = shown().current.all;
  expect(nameOf(undefined)).toBe("Unknown");
  expect(nameOf("")).toBe("Unknown");
  expect(nameOf("nobody@example.com")).toBe("nobody@example.com");
});

it("shows the rows before they are counted, and keeps the counts from page to page", async () => {
  let count = () => {};
  const counted = new Promise<void>((done) => { count = done; });
  const asked: string[] = [];
  const handler = http.get("/api/v1/portal/sites/list", async ({ request }) => {
    const q = new URL(request.url).searchParams;
    asked.push(`${q.get("only")} ${q.get("page") ?? 1}`);
    if (q.get("only") === "counts") {
      await counted;
      return mockList(request, sites, list);
    }
    const page = Number(q.get("page") ?? 1);
    return HttpResponse.json({ items: sites.slice(page * 2 - 2, page * 2), total: Math.min(5, page * 2 + 1), all: 0, filters: {}, capped: page < 3, page, per_page: 2 });
  });
  serve(handler, ...handlers);
  const page = shown("", { countsApart: true });
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  expect(page.current.all).toMatchObject({ total: 3, all: undefined, atLeast: true, load: undefined });
  expect(page.current.all.choices("by")).toEqual([]);
  await act(async () => count());
  await waitFor(() => expect(page.current.all).toMatchObject({ total: 5, all: 5, atLeast: undefined }));
  expect(page.current.all.choices("by")).toHaveLength(2);
  act(() => page.current.onState({ ...page.current.state, page: 2 }));
  await waitFor(() => expect(page.current.all.rows.map((s) => s.id)).toEqual(["3", "4"]));
  expect(page.current.all.total).toBe(5);
  expect(asked).toEqual(["rows 1", "counts 1", "rows 2"]);
});

const byName = { found: (s: Site) => ({ names: [s.name], owners: [{ address: s.by }] }) };

/** The requests of the list, each with its search and how many rows it asks for. */
function counted() {
  const asked: string[] = [];
  serve(http.get("/api/v1/portal/sites/list", async ({ request }) => {
    const q = new URL(request.url).searchParams;
    asked.push(`${q.get("q") ?? ""}/${q.get("per_page")}`);
    // The server takes its time over a search, and none over the rows.
    if (q.get("q")) await new Promise((done) => setTimeout(done, 300));
    return mockList(request, sites, { ...list, named: (s) => s.name });
  }), ...handlers);
  return asked;
}

it("shows what a search finds among all rows before the server answers, and then the server's answer", async () => {
  sites = [...make(5), { id: "9", name: "3", by: "", at: "" }];
  const asked = counted();
  const page = shown("", byName);
  await waitFor(() => expect(asked).toEqual(["/2", "/200"]));
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));

  act(() => page.current.onState({ ...page.current.state, q: "3" }));
  // The best match is first, without the pause after the last key.
  expect(page.current.all.rows.map((s) => s.name)).toEqual(["3", "Site 3"]);
  expect(page.current.all).toMatchObject({ total: 2, load: undefined });
  expect(asked).toHaveLength(2);

  // Somebody else made a site since the rows were read: the server's answer has it.
  sites = [{ id: "10", name: "3 more", by: "", at: "" }, ...sites];
  await waitFor(() => expect(page.current.all.total).toBe(3));
  expect(asked).toEqual(["/2", "/200", "3/2"]);

  act(() => page.current.onState({ ...page.current.state, q: "" }));
  await waitFor(() => expect(page.current.all.total).toBe(7));
});

it("asks for the rows once where the first answer holds them all", async () => {
  sites = make(2);
  const asked = counted();
  const page = shown("", byName);
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  act(() => page.current.onState({ ...page.current.state, q: "site 2" }));
  expect(page.current.all.rows.map((s) => s.name)).toEqual(["Site 2"]);
  expect(asked).toEqual(["/2"]);
});

it("finds a row by its owner's name, and leaves a list of more rows than one answer holds to the server", async () => {
  counted();
  const page = shown("", byName);
  await waitFor(() => expect(page.current.all.choices("by")[0]!.label).toBe("Sarah Chen"));
  await waitFor(() => expect(page.current.all.rows).toHaveLength(2));
  // The name comes a moment after the rows.
  await act(() => new Promise((done) => setTimeout(done, 50)));
  act(() => page.current.onState({ ...page.current.state, q: "chen" }));
  expect(page.current.all).toMatchObject({ total: 3, load: undefined });

  sites = make(201);
  const long = shown("", byName);
  await waitFor(() => expect(long.current.all.total).toBe(201));
  await act(() => new Promise((done) => setTimeout(done, 50)));
  act(() => long.current.onState({ ...long.current.state, q: "site 20" }));
  expect(long.current.all.load).toBe("searching");
  await waitFor(() => expect(long.current.all.total).toBe(4));
});
