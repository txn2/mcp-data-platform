import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { WebAnswer } from "@/api/portal/hooks/knowledgeWeb";
import { compareOrdinal } from "@/lib/sortByName";
import { hushToast } from "@/lib/toast";
import { pagesNow } from "@/mocks/data/pages";
import { knowledgePageHandlers } from "@/mocks/handlers/knowledgePages";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { viewPath } from "./address";

const EVERYTHING = "/api/v1/portal/knowledge-pages/graph/everything";
const page = (id: string) => `mcp:knowledge_page:${id}`;
const RETURNS = page("returns");
const SALES = "mcp:dataset:(trino,shop,sales.receipts)";

const WEB: WebAnswer = {
  cut: false,
  nodes: [
    { ref: RETURNS, kind: "knowledge_page", name: "Returns", hidden: 2 },
    { ref: page("stores"), kind: "knowledge_page", name: "Stores" },
    { ref: page("alone"), kind: "knowledge_page", name: "Holiday plan" },
    { ref: SALES, kind: "dataset", name: "sales.receipts" },
    { ref: "mcp:dataset:(trino,shop,sales.old)", kind: "dataset", name: "sales.old", state: "deleted" },
    { ref: "mcp:script:nightly", kind: "script", name: "Nightly" },
    { ref: "mcp:asset:report", kind: "asset", name: "Report" },
    { ref: "mcp:prompt:a", kind: "prompt", name: "Ask" },
    { ref: "mcp:asset:b", kind: "asset", name: "Answer" },
  ],
  edges: [
    { from: RETURNS, to: SALES, how: ["text"] },
    { from: RETURNS, to: page("stores"), how: ["text", "hand"] },
    { from: page("stores"), to: RETURNS, how: ["text"] },
    { from: page("stores"), to: "mcp:dataset:(trino,shop,sales.old)", how: ["text"] },
    { from: "mcp:script:nightly", to: SALES, how: ["reads"] },
    { from: "mcp:script:nightly", to: "mcp:asset:report", how: ["makes"] },
    { from: "mcp:prompt:a", to: "mcp:asset:b", how: ["uses"] },
  ],
};

/** What was written on the canvas, and with which color the last lines were drawn. */
let written: string[];
let restore: () => void;

function fakeCanvas() {
  const g = new Proxy<Record<string, unknown>>({}, {
    get: (known, key) => known[key as string] ?? ((text: string) => (key === "fillText" ? written.push(text) : key === "measureText" ? { width: text.length * 6 } : key === "clearRect" ? (written = []) : undefined)),
  });
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation((() => g) as never);
  vi.stubGlobal("Path2D", class {});
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(600);
}

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  written = [];
  fakeCanvas();
  restore = pagesNow();
});
afterEach(() => {
  cleanup();
  hushToast();
  restore();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const answers = (body: object, status = 200) => http.get(EVERYTHING, () => HttpResponse.json(body, { status }));
const open = (view: Parameters<typeof viewPath>[0] = {}, ...first: HttpHandler[]) => openKnowledge(viewPath(view), ...first, answers(WEB), ...knowledgePageHandlers);
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const panel = () => within(screen.getByRole("complementary", { name: "Details" }));
const address = () => new URLSearchParams(window.location.search);
const drawing = () => screen.findByRole("application");
async function choose(box: string, text: string) {
  const field = await screen.findByRole("combobox", { name: box });
  fireEvent.focus(field);
  fireEvent.change(field, { target: { value: text } });
  fireEvent.mouseDown(await screen.findByRole("option", { name: new RegExp(`^${text}`) }));
}

describe("the graph", () => {
  it("opens on the whole network, with nothing to choose first", async () => {
    open();
    expect(await screen.findByRole("heading", { name: "9 items, 7 links" })).toBeVisible();
    await waitFor(() => expect(written).toEqual(expect.arrayContaining(["No links", "Returns"])));
    expect(panel().getByRole("region", { name: "Topics" })).toBeVisible();
    expect(panel().getByRole("button", { name: /^sales\.receipts.*2 links/ })).toBeVisible();
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  });

  it("shows what a selected item links to and what links to it, and what the reader may not open", async () => {
    open();
    await choose("Search items", "Returns");
    expect(await panel().findByRole("heading", { name: "Returns" })).toBeVisible();
    expect(address().get("item")).toBe(RETURNS);
    const list = (name: string) => within(panel().getByRole("region", { name })).getAllByRole("button").map((b) => b.textContent);
    expect(list("Mentions")).toEqual(expect.arrayContaining(["sales.receiptsTable", "StoresPage"]));
    expect(list("Mentioned in")).toEqual(["StoresPage"]);
    expect(panel().getByText("2 more items are linked with it. You do not have access to them.")).toBeVisible();
    expect(panel().getByRole("link", { name: "Open page" })).toHaveAttribute("href", expect.stringContaining("/knowledge/pages/returns"));
    fireEvent.click(panel().getByRole("button", { name: /^sales\.receipts/ }));
    expect(await panel().findByRole("region", { name: "Read by" })).toHaveTextContent("Nightly");
    fireEvent.click(panel().getByRole("button", { name: "Close" }));
    expect(await screen.findByRole("heading", { name: "9 items, 7 links" })).toBeVisible();
  });

  it("shows only the links of one item, up to three steps from it, and goes back", async () => {
    open({ item: RETURNS });
    await press("Show only links of this item");
    await waitFor(() => expect([...written].sort(compareOrdinal)).toEqual(["Returns", "Stores", "sales.receipts"]));
    await press("2 steps");
    await waitFor(() => expect(written).toContain("Nightly"));
    expect(address().get("steps")).toBe("2");
    await press("Full graph");
    expect(address().get("around")).toBeNull();
    expect(address().get("item")).toBe(RETURNS);
  });

  it("finds how two items are linked, and says it in words", async () => {
    open();
    await press("Find a connection");
    await choose("From", "Returns");
    await choose("To", "Report");
    expect(await panel().findByRole("heading", { name: "Connection found" })).toBeVisible();
    expect(panel().getByText("The shortest connection between them, in 3 steps.")).toBeVisible();
    expect(["mentions", "is read by", "creates"].map((w) => panel().getByText(w).textContent)).toHaveLength(3);
    await press("Select other items");
    expect(await screen.findByText("Select two items to see how they are linked.")).toBeVisible();
    expect(screen.queryByText(/These items are not linked/)).toBeNull();
  });

  it("says when two items are not linked at all", async () => {
    open({ from: RETURNS, to: "mcp:prompt:a" });
    expect(await screen.findByText("These items are not linked directly or through other items.")).toBeVisible();
  });

  it("lists what needs a look", async () => {
    open();
    await press(/^Pages without links/);
    expect(panel().getByRole("button", { name: /^Holiday plan/ })).toBeVisible();
    expect(address().get("check")).toBe("unlinked");
    fireEvent.click(panel().getByRole("button", { name: /^Holiday plan/ }));
    expect(await panel().findByText(/This page has no links/)).toBeVisible();
    fireEvent.click(panel().getByRole("button", { name: "Close" }));
    await press(/^Deleted items that are still linked/);
    fireEvent.click(panel().getByRole("button", { name: /^sales\.old/ }));
    expect(await panel().findByText("This table was deleted. 1 item still links to it.")).toBeVisible();
    expect(panel().queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("shows a topic, what is in it and which topics it is linked with", async () => {
    open();
    const topics = within(await screen.findByRole("region", { name: "Topics" })).getAllByRole("button");
    fireEvent.click(topics[0]!);
    expect(await panel().findByRole("region", { name: "Most linked in this topic" })).toBeVisible();
    expect(panel().getByText(/items that mostly link to each other: /)).toBeVisible();
    expect(address().get("topic")).not.toBeNull();
    expect(panel().getByRole("region", { name: "Linked topics" })).toBeVisible();
  });

  it("hides a type, and offers to show them again when all are hidden", async () => {
    open({ off: ["knowledge_page", "dataset", "script", "asset"] });
    await press(/^Prompts/);
    expect(await screen.findByText("All types are hidden")).toBeVisible();
    await press("Show all types");
    expect(address().get("off")).toBeNull();
    expect(await drawing()).toBeVisible();
  });

  it("has the same items as a table, in the order of any column", async () => {
    open({ view: "table" });
    const rows = async () => within(await screen.findByRole("table", { name: "Items of the graph" })).getAllByRole("row").slice(1).map((r) => r.textContent);
    expect(await rows()).toHaveLength(9);
    expect((await rows())[0]).toMatch(/^Returns/);
    await press("Name");
    expect((await rows())[0]).toMatch(/^Answer/);
    await press("Name");
    expect((await rows())[0]).toMatch(/^Stores/);
    await press("Stores");
    expect(await panel().findByRole("heading", { name: "Stores" })).toBeVisible();
    expect(address().get("view")).toBe("table");
  });
});

describe("the drawing", () => {
  const at = { clientX: 5, clientY: 5, button: 0 };
  /** jsdom has no pointer events of its own with a place. */
  const pointer = (el: Element, type: string, init: object) => fireEvent(el, Object.assign(new MouseEvent(type, { bubbles: true, cancelable: true, ...init }), { pointerId: 1, pointerType: "mouse" }));

  it("is moved with the keys and the pointer, and a press beside every item clears the selection", async () => {
    open({ item: RETURNS });
    const canvas = await drawing();
    fireEvent.keyDown(canvas, { key: "ArrowLeft" });
    fireEvent.keyDown(canvas, { key: "+" });
    pointer(canvas, "pointerdown", at);
    pointer(canvas, "pointermove", { ...at, clientX: 60 });
    pointer(canvas, "pointerup", { ...at, clientX: 60 });
    expect(address().get("item")).toBe(RETURNS);
    pointer(canvas, "pointerdown", at);
    pointer(canvas, "pointerup", at);
    await waitFor(() => expect(address().get("item")).toBeNull());
  });

  it("clears the selection with Escape", async () => {
    open({ item: RETURNS });
    fireEvent.keyDown(await drawing(), { key: "Escape" });
    await waitFor(() => expect(address().get("item")).toBeNull());
  });

  it("draws the columns by type", async () => {
    open({ view: "type" });
    await waitFor(() => expect(written).toEqual(expect.arrayContaining(["Tables", "Automations", "Assets", "Knowledge pages"])));
  });
});

describe("when there is nothing to draw", () => {
  it("asks for an item that the usual answer does not hold", async () => {
    const far = "mcp:asset:far";
    const more = { ...WEB, nodes: [...WEB.nodes, { ref: far, kind: "asset", name: "Far away" }], edges: [...WEB.edges, { from: RETURNS, to: far, how: ["text"] as const }] };
    open({ around: far }, http.get(EVERYTHING, ({ request }) => HttpResponse.json(new URL(request.url).searchParams.get("ref") === far ? more : WEB)));
    await waitFor(() => expect(written).toContain("Far away"));
  });

  it("says when an item is not there, and shows the whole network instead", async () => {
    open({ around: "mcp:asset:gone" }, http.get(EVERYTHING, ({ request }) => (new URL(request.url).searchParams.get("ref") ? HttpResponse.json({ status: 404, title: "Not found" }, { status: 404 }) : undefined)));
    expect(await screen.findByText("This item is not in the graph")).toBeVisible();
    await press("Show full graph");
    expect(await drawing()).toBeVisible();
  });

  it("says when it could not be loaded, and tries again", async () => {
    let first = true;
    open({}, http.get(EVERYTHING, () => {
      if (!first) return HttpResponse.json(WEB);
      first = false;
      return HttpResponse.json({ status: 500, title: "Error" }, { status: 500 });
    }));
    expect(await screen.findByText("The graph could not be loaded")).toBeVisible();
    await press("Try again");
    expect(await drawing()).toBeVisible();
  });

  it("says what will be here when there is nothing yet", async () => {
    open({}, answers({ nodes: [], edges: [], cut: false }));
    expect(await screen.findByText("No links yet")).toBeVisible();
    expect(await button("New page")).toBeVisible();
  });

  it("says when not all items are shown", async () => {
    open({}, answers({ ...WEB, cut: true }));
    expect(await screen.findByText("Not all items are shown.")).toBeVisible();
  });
});
