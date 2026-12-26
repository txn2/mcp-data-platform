import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { WebAnswer } from "@/api/portal/hooks/knowledgeWeb";
import { hushToast, useToastState } from "@/lib/toast";
import { pagesNow } from "@/mocks/data/pages";
import { knowledgePageHandlers } from "@/mocks/handlers/knowledgePages";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { useAuthStore } from "@/stores/auth";
import { graphPath, readView, viewPath } from "./address";
import { allFacts, aroundFacts, countKinds, narrowed, saySteps, sidesOf, wayHeads } from "./drawn";

const PATH = "/api/v1/portal/knowledge-pages/graph";
const RETURNS = "mcp:knowledge_page:kp-returns";
const REVENUE = "mcp:knowledge_page:kp-seed-2";
const PRICES = "mcp:dataset:(trino,acme-warehouse,iceberg.analytics.product_prices)";

let restore: () => void;
beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  localStorage.clear();
  restore = pagesNow();
});
afterEach(() => {
  cleanup();
  hushToast();
  restore();
  vi.unstubAllGlobals();
});

const tableFacts = http.get("/api/v1/portal/catalog/dataset", () => HttpResponse.json({ reference: PRICES, aspects: { description: "Every price, day by day", owners: [{ owner: "lena@example.com" }] }, names: {} }));
const open = (view: Parameters<typeof viewPath>[0] = {}, ...first: HttpHandler[]) => openKnowledge(viewPath(view), ...first, tableFacts, ...knowledgePageHandlers);
const answers = (what: string, body: object, status = 200) => http.get(`${PATH}/${what}`, () => HttpResponse.json(body, { status }));
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const box = (ref: string) => waitFor(() => {
  const found = document.querySelector<HTMLElement>(`[data-spot="box:${CSS.escape(ref)}"]`);
  expect(found).not.toBeNull();
  return found!;
});
const address = () => window.location.search;

const web: WebAnswer = {
  cut: false,
  nodes: [
    { ref: "mcp:knowledge_page:a", kind: "knowledge_page", name: "Returns", tags: ["stores"], step: 0, hidden: 0 },
    { ref: "mcp:dataset:(t,c,old)", kind: "dataset", name: "old", state: "deleted", step: 1, hidden: 0 },
    { ref: "mcp:dataset:(t,c,new)", kind: "dataset", name: "new", state: "unknown", step: 1, hidden: 0 },
    { ref: "mcp:script:s", kind: "script", name: "Nightly", step: 1, hidden: 0 },
    { ref: "mcp:asset:r", kind: "asset", name: "Report", step: 2, hidden: 0 },
    { ref: "mcp:knowledge_page:b", kind: "knowledge_page", name: "Alone", hidden: 0 },
    { ref: "mcp:knowledge_page:c", kind: "knowledge_page", name: "Linked with something closed", hidden: 1 },
    { ref: "mcp:thing:x", kind: "thing", name: "New kind", hidden: 0 },
  ],
  edges: [
    { from: "mcp:knowledge_page:a", to: "mcp:dataset:(t,c,old)", how: ["text"] },
    { from: "mcp:knowledge_page:a", to: "mcp:dataset:(t,c,new)", how: ["hand"] },
    { from: "mcp:script:s", to: "mcp:knowledge_page:a", how: ["reads"] },
    { from: "mcp:script:s", to: "mcp:asset:r", how: ["makes"] },
  ],
};
const refs = (nodes: { ref: string }[]) => nodes.map((n) => n.ref.split(":")[2]);

describe("the address of a view", () => {
  it("leaves out what is as usual, and reads back what it wrote", () => {
    expect(viewPath({})).toBe("/knowledge/graph");
    expect(graphPath("mcp:asset:a")).toBe("/knowledge/graph?around=mcp%3Aasset%3Aa");
    const view = { show: "all" as const, around: "x", to: "y", steps: 3, tag: "stores", only: "deleted" as const, off: ["asset", "tag"], item: "z" };
    expect(readView(viewPath(view))).toEqual(view);
  });

  it("falls back where the address says something unknown", () => {
    expect(readView("/knowledge/graph?show=spiral&steps=9&only=few")).toEqual({ show: "around", around: "", to: "", steps: 1, tag: "", only: "", off: [], item: "" });
  });
});

describe("what is drawn", () => {
  it("stands what refers to an item on its left, and what it refers to on its right", () => {
    const sides = sidesOf(web.edges, "mcp:knowledge_page:a");
    expect(Object.fromEntries(sides)).toEqual({ "mcp:knowledge_page:a": 0, "mcp:dataset:(t,c,old)": 1, "mcp:dataset:(t,c,new)": 1, "mcp:script:s": -1, "mcp:asset:r": -2 });
  });

  it("keeps the item in the middle when its kind is off, and drops lines to what is not drawn", () => {
    const { nodes, edges } = aroundFacts(web, ["knowledge_page", "dataset"]);
    expect(nodes.map((n) => n.name)).toEqual(["Returns", "Nightly", "Report", "New kind"]);
    expect(edges).toHaveLength(2);
    expect(aroundFacts(web, []).nodes.find((n) => n.name === "new")?.note).toBe("not in the catalog");
  });

  it("finds pages that stand alone, and what still links to deleted items", () => {
    expect(refs(narrowed(web, "alone"))).toEqual(["b"]);
    expect(refs(narrowed(web, "deleted"))).toEqual(["a", "(t,c,old)"]);
    expect(allFacts(web, { only: "", off: [] }).nodes.map((n) => n.column)).toEqual([0, 2, 2, 3, 3, 0, 0, 2]);
  });

  it("counts kinds in the order of the columns", () => {
    expect(countKinds(web.nodes).map((k) => `${k.kind} ${k.count}`)).toEqual(["knowledge_page 3", "dataset 2", "asset 1", "script 1", "thing 1"]);
  });

  it("says each step of a way as a sentence", () => {
    expect(saySteps(web)).toEqual(["“Returns” refers to “old”, in its text.", "“Returns” refers to “new”, added by hand.", "“Nightly” reads “Returns”.", "“Nightly” makes “Report”."]);
    expect(wayHeads(3)).toEqual({ 0: "From here", 1: "Step 1", 2: "To here" });
  });
});

describe("around one item", () => {
  it("asks what to start with", async () => {
    open();
    expect(await screen.findByText("Choose something to start with")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Find the way/ })).toBeNull();
  });

  it("draws it, and tells about the chosen one in the address", async () => {
    open({ around: RETURNS });
    expect(await screen.findByRole("region", { name: "Around “Returns without a receipt”" })).toBeInTheDocument();
    fireEvent.click(await box(PRICES));
    const about = await screen.findByRole("complementary", { name: "About product_prices" });
    expect(await within(about).findByText("Every price, day by day")).toBeInTheDocument();
    expect(within(about).getByText("lena@example.com")).toBeInTheDocument();
    expect(await within(about).findByText(/Through any number of steps/)).toBeInTheDocument();
    expect(readView(address()).item).toBe(PRICES);
    fireEvent.click(within(about).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(readView(address()).item).toBe(""));
  });

  it("puts another one in the middle, and back", async () => {
    open({ around: RETURNS, item: REVENUE });
    await press("Put it in the middle");
    expect(await screen.findByRole("region", { name: "Around “Revenue Definition”" })).toBeInTheDocument();
    expect(useToastState.getState().shown?.text).toBe("“Revenue Definition” is in the middle");
    useToastState.getState().shown!.undo!();
    expect(await screen.findByRole("region", { name: "Around “Returns without a receipt”" })).toBeInTheDocument();
    expect(readView(address()).item).toBe(REVENUE);
  });

  it("goes further, and leaves kinds out", async () => {
    const sent = open({ around: RETURNS });
    await screen.findByRole("region", { name: /Around/ });
    await press("2");
    await waitFor(() => expect(sent.some((r) => r.path.includes("steps=2"))).toBe(true));
    await press(/^Tables/);
    await waitFor(() => expect(readView(address()).off).toEqual(["dataset"]));
    await waitFor(() => expect(document.querySelector(`[data-spot="box:${CSS.escape(PRICES)}"]`)).toBeNull());
    await press("All kinds");
    await box(PRICES);
  });

  it("says how much is hidden, and that not everything is drawn", async () => {
    open({ around: "mcp:knowledge_page:a" }, answers("around", { ...web, cut: true, nodes: web.nodes.map((n) => (n.step === 0 ? { ...n, hidden: 2 } : n)) }));
    expect(await screen.findByText(/2 more items are connected with “Returns”/)).toBeInTheDocument();
    expect(screen.getByText("Not everything is drawn.")).toBeInTheDocument();
  });

  it("says what a deleted item is, and what to do", async () => {
    open({ around: "mcp:knowledge_page:a", item: "mcp:dataset:(t,c,old)" }, answers("around", web));
    expect(await screen.findByText(/Remove or replace that link/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open table" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Find the way from here/ })).toBeNull();
  });

  it("says when the catalog does not know a table, and when it did not answer", async () => {
    const table = { around: "mcp:knowledge_page:a", item: "mcp:dataset:(t,c,new)" };
    const catalog = (status: number) => http.get("/api/v1/portal/catalog/dataset", () => HttpResponse.json({ status, detail: "no" }, { status }));
    open(table, catalog(404), answers("around", web));
    expect(await screen.findByText(/The catalog does not know this table/)).toBeInTheDocument();
    cleanup();
    const sent = open(table, catalog(500), answers("around", web));
    expect(await screen.findByText(/could not be loaded/)).toBeInTheDocument();
    const asked = () => sent.filter((r) => r.path.includes("catalog/dataset")).length;
    const before = asked();
    await press("Try again");
    await waitFor(() => expect(asked()).toBeGreaterThan(before));
  });

  it("says when the item is gone, and when it did not load", async () => {
    open({ around: "mcp:knowledge_page:nope" });
    expect(await screen.findByText("This item is not here")).toBeInTheDocument();
    expect(screen.queryByText(/mcp:/)).toBeNull();
    cleanup();
    open({ around: RETURNS }, answers("around", { status: 500, detail: "no" }, 500));
    expect(await screen.findByText("The graph could not be loaded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});

describe("the way between two items", () => {
  it("is found by naming the second one, and said in sentences", async () => {
    open({ around: RETURNS });
    await press(/Find the way to something else/);
    expect(await screen.findByText("Where should the way from “Returns without a receipt” lead?")).toBeInTheDocument();
    const to = screen.getByRole("combobox", { name: "To" });
    fireEvent.focus(to);
    fireEvent.change(to, { target: { value: "revenue def" } });
    fireEvent.click(await screen.findByRole("option", { name: /^Revenue Definition/ }));
    expect(await screen.findByText("They are connected directly")).toBeInTheDocument();
    expect(screen.getByText("“Returns without a receipt” refers to “Revenue Definition”, in its text.")).toBeInTheDocument();
    await press("Leave the way");
    expect(await screen.findByRole("region", { name: /^Around/ })).toBeInTheDocument();
  });

  it("says when nothing connects them, or when it was not looked far enough", async () => {
    open({ show: "way", around: RETURNS, to: "mcp:knowledge_page:kp-old" });
    expect(await screen.findByText("These two are not connected")).toBeInTheDocument();
    expect(await screen.findByText(/Nothing leads from “Returns without a receipt” to “Prices in spring”/)).toBeInTheDocument();
    await press("Show what is around the first");
    expect(await screen.findByRole("region", { name: /^Around/ })).toBeInTheDocument();
    cleanup();
    open({ show: "way", around: RETURNS, to: REVENUE }, answers("way", { found: false, nodes: [], edges: [], cut: true }));
    expect(await screen.findByText(/The search stopped after ten steps/)).toBeInTheDocument();
  });

  it("asks for a beginning, and for two different ends", async () => {
    open({ show: "way" });
    expect(await screen.findByText("Where should the way start?")).toBeInTheDocument();
    cleanup();
    open({ show: "way", around: RETURNS, to: RETURNS });
    expect(await screen.findByText("Both ends are the same")).toBeInTheDocument();
  });
});

describe("everything", () => {
  const everything = (body: Partial<WebAnswer>) => answers("everything", { nodes: [], edges: [], cut: false, pages: 0, alone: 0, deleted: 0, ...body });

  it("shows only pages that stand alone, or what was deleted", async () => {
    open({ show: "all" });
    expect(await screen.findByRole("region", { name: "Everything" })).toBeInTheDocument();
    await press(/^Deleted/);
    expect(await screen.findByRole("region", { name: "Deleted items and the items that still link to them" })).toBeInTheDocument();
    await press(/^Not connected to anything/);
    expect(await screen.findByRole("region", { name: "Not connected to anything" })).toBeInTheDocument();
    await press(/^Not connected to anything/);
    expect(await screen.findByRole("region", { name: "Everything" })).toBeInTheDocument();
  });

  it("says when the kinds that would be seen are off", async () => {
    open({ show: "all", only: "alone", off: ["knowledge_page"] }, everything(web));
    expect(await screen.findByText(/Knowledge pages are switched off. 1 item is hidden/)).toBeInTheDocument();
    await press("Show all kinds");
    expect(await screen.findByRole("region", { name: "Not connected to anything" })).toBeInTheDocument();
  });

  it("offers the way back when nothing has the tag, or nothing was deleted", async () => {
    open({ show: "all", tag: "travel" }, everything({}));
    expect(await screen.findByText("Nothing has the tag “travel”")).toBeInTheDocument();
    await press("Show all tags");
    await waitFor(() => expect(readView(address()).tag).toBe(""));
    cleanup();
    open({ show: "all", only: "deleted" }, everything({ nodes: [web.nodes[5]!] }));
    expect(await screen.findByText("Nothing here was deleted")).toBeInTheDocument();
    await press("Show everything");
    expect(await screen.findByRole("region", { name: "Everything" })).toBeInTheDocument();
  });

  it("offers the first page only to those who write", async () => {
    open({ show: "all" }, everything({}));
    expect(await button("Write the first page")).toBeInTheDocument();
    cleanup();
    useAuthStore.setState({ user: { user_id: "d", email: "d@example.com", roles: [], is_admin: false, portal: { knowledge: "read" } } });
    open({ show: "all" }, everything({}));
    expect(await screen.findByText("There is nothing to connect yet")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Write the first page" })).toBeNull();
  });
});
