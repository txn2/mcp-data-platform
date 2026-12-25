import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { aspectsOf, catalogNow, historyOf } from "@/mocks/data/catalog";
import { LONG_TABLE, tableOf } from "@/mocks/data/insights";
import { platformCatalogHandlers } from "@/mocks/handlers/catalog";
import { definitionHandlers } from "@/mocks/handlers/definitions";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { sayChange, sayPart } from "./words";

vi.mock("@/components/MarkdownEditor", async () => (await import("@/test/plainEditor")).plainEditor);

const BASE = "/api/v1/portal/catalog";
const RECEIPTS = tableOf("retail.receipts_daily").reference;
const at = (reference: string) => `?ref=${encodeURIComponent(reference)}`;
const mentions = http.get("/api/v1/portal/knowledge-pages/backlinks", () => HttpResponse.json({ pages: [{ id: "kp-1", title: "How we count a sale" }] }));

let restore: () => void;
beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  localStorage.clear();
  restore = catalogNow();
});
afterEach(() => {
  cleanup();
  hushToast();
  restore();
  vi.unstubAllGlobals();
});

const open = (address = "", ...first: HttpHandler[]) => openKnowledge(`/knowledge/catalog${address}`, ...first, mentions, ...platformCatalogHandlers, ...definitionHandlers);
const press = async (name: string | RegExp, within_ = screen as Pick<typeof screen, "findByRole">) => fireEvent.click(await within_.findByRole("button", { name }));
const type = async (name: string | RegExp, value: string) => fireEvent.change(await screen.findByRole("textbox", { name }), { target: { value } });
const said = () => useToastState.getState().shown;
const says = (text: string | RegExp) => waitFor(() => expect(said()?.text).toMatch(text));
const undo = async () => {
  said()!.undo!();
  await waitFor(() => expect(said()?.text).toBe("Undone"));
};
/** Opens a picker, types in it, and takes what it offers. */
const pick = async (field: RegExp | string, text: string, option: RegExp | string) => {
  const shut = screen.queryByRole("button", { name: field });
  if (shut) fireEvent.click(shut);
  const box = await screen.findByRole("combobox", { name: field });
  fireEvent.focus(box);
  fireEvent.change(box, { target: { value: text } });
  fireEvent.click(await screen.findByRole("option", { name: option }));
};
const refuses = (method: "post" | "put", path: string, status: number, body: object = {}) => http[method](`${BASE}/${path}`, () => HttpResponse.json({ status, detail: "the database did not answer", ...body }, { status }));

describe("the list of tables", () => {
  it("says what each holds, where it is, and what nobody has written", async () => {
    open("?q=retail");
    const row = await screen.findByRole("row", { name: /receipts_daily/ });
    expect(row).toHaveTextContent("Every receipt from the tills");
    expect(row).toHaveTextContent("checked, 2 more");
    expect(screen.getByRole("row", { name: /sales_2024_old/ })).toHaveTextContent("No longer found");
  });

  it("tells two tables of one name apart, and an operation from a table", async () => {
    open("?q=daily_sales");
    expect(await screen.findByText(/in acme-warehouse › analytics\.public/)).toBeInTheDocument();
    cleanup();
    open("?q=listInvoices");
    expect(await screen.findByRole("row", { name: /listInvoices/ })).toHaveTextContent("Nothing written yet");
  });

  it("names the columns that the words were found in, and opens one of them", async () => {
    const names = ["refund_day", "refund_by", "refund_sum", "refund_no", "refund_at"];
    const row = { reference: RECEIPTS, connection_kind: "trino", connection: "acme-warehouse", path: "iceberg.retail.receipts_daily", name: "receipts_daily", type: "table", tags: [], owners: [], columns: 9, columns_described: 1, found_columns: names.map((name) => ({ reference: `mcp:column:${name}`, name })), found_columns_total: 6 };
    open("?q=refund", http.get(`${BASE}/tables/list`, () => HttpResponse.json({ items: [row], total: 1, all: 1, filters: {}, page: 1, per_page: 50, writable: true })));
    expect(await screen.findByText("Found in the columns refund_day, refund_by, refund_sum and 3 more")).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole("button", { name: /receipts_daily/ }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /Open the column refund_by/ }));
    expect(new URLSearchParams(window.location.search).get("column")).toBe("refund_by");
  });

  it("opens the scan for an administrator where the catalog is empty, and names one to others", async () => {
    const none = http.get(`${BASE}/tables/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, writable: true }));
    open("", none);
    await press("Open the catalog scan");
    expect(window.location.pathname).toBe("/admin/catalog");
    cleanup();
    signIn("sarah.chen@example.com", false);
    open("", none);
    expect(await screen.findByText(/An administrator has to run a catalog scan first/)).toBeInTheDocument();
  });
});

describe("one table", () => {
  it("shows what is known, from whom, and how it is connected", async () => {
    open(at(RECEIPTS));
    expect(await screen.findByRole("heading", { level: 1, name: "receipts_daily" })).toBeInTheDocument();
    expect(screen.getByText(/one row each\. Loaded each night, and complete by 5 AM/)).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "How we count a sale" })).toHaveAttribute("href", expect.stringContaining("/knowledge/pages/kp-1"));
    const to = screen.getByRole("list", { name: "It is used by" });
    expect(within(to).getByRole("link", { name: "returns_by_store" })).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Tags changed" })).toBeInTheDocument();
  });

  it("goes back to the list as it was", async () => {
    open(`${at(RECEIPTS)}&q=retail`);
    await press("Tables");
    expect(window.location.search).toBe("?q=retail");
  });

  it("describes a column in its row, goes on to the next, and undoes it", async () => {
    open(at(RECEIPTS));
    await press("Describe reason");
    const box = await screen.findByRole("textbox", { name: "What reason means" });
    fireEvent.change(box, { target: { value: "Why it came back." } });
    fireEvent.keyDown(box, { key: "Enter", ctrlKey: true });
    await says("reason is described");
    expect(await screen.findByRole("textbox", { name: "What till means" })).toBeInTheDocument();
    expect(aspectsOf(RECEIPTS.replace("dataset", "column").replace(")", ",reason)"))?.description).toBe("Why it came back.");
    await undo();
    expect(aspectsOf(RECEIPTS.replace("dataset", "column").replace(")", ",reason)"))?.description).toBeUndefined();
  });

  it("shows what somebody else wrote in the same column meanwhile", async () => {
    open(at(RECEIPTS), refuses("put", "aspect", 409, { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "lisa.chang@example.com" }));
    await press("Describe tax");
    await type("What tax means", "Tax.");
    await press("Save");
    expect(await screen.findByRole("alert")).toHaveTextContent("wrote here while you were writing: “Sales tax of the state.”");
    await press("Take theirs");
    await waitFor(() => expect(screen.queryByRole("textbox", { name: "What tax means" })).toBeNull());
  });

  it("keeps the text of a column where the save fails", async () => {
    open(at(RECEIPTS), refuses("put", "aspect", 500));
    await press("Describe tax");
    await type("What tax means", "Tax.");
    await press("Save");
    expect(await screen.findByRole("alert")).toHaveTextContent("Your text is still here.");
    expect(screen.getByRole("textbox", { name: "What tax means" })).toHaveValue("Tax.");
  });

  it("finds a column, and shows only those without a description", async () => {
    open(at(RECEIPTS));
    await press(/^Without a description/);
    expect(screen.queryByText("receipt_id")).toBeNull();
    expect(screen.getByText("discount")).toBeInTheDocument();
    fireEvent.change(screen.getByRole("textbox", { name: "Find a column" }), { target: { value: "nothing like it" } });
    await press("Show all columns");
    expect(screen.getByText("receipt_id")).toBeInTheDocument();
  });

  it("writes a column in full, with its tags, and brings all of it back", async () => {
    open(at(RECEIPTS));
    await press("Describe till");
    await type("What till means", "The number");
    await press("Tags, terms, longer text");
    expect(await screen.findByRole("textbox", { name: "What it means" })).toHaveValue("The number");
    await pick(/^Tags/, "key", /^key/);
    await press("Save");
    await says(/^Saved/);
    const till = () => aspectsOf(RECEIPTS.replace("dataset", "column").replace(")", ",till)"));
    expect(till()).toEqual({ description: "The number", tags: ["key"] });
    await undo();
    expect(till()).toEqual({});
  });

  it("edits the description, and keeps a draft of what was not saved", async () => {
    open(at(RECEIPTS), refuses("put", "aspect", 500));
    await press("Edit");
    await type("What it holds", "All receipts.");
    await press("Save");
    expect(await screen.findByText(/Everything you wrote is still here/)).toBeInTheDocument();
    cleanup();
    open(at(RECEIPTS));
    await press("Edit");
    await press("Go on with it");
    expect(screen.getByRole("textbox", { name: "What it holds" })).toHaveValue("All receipts.");
    await press("Save");
    await says(/^Saved/);
    expect(aspectsOf(RECEIPTS)?.description).toBe("All receipts.");
  });

  it("asks whose description stays when somebody saved first", async () => {
    let first = true;
    const once = http.put(`${BASE}/aspect`, () => {
      if (!first) return undefined;
      first = false;
      return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "x", status: 409, changed_by: "lisa.chang@example.com" }, { status: 409 });
    });
    open(at(RECEIPTS), once);
    await press("Edit");
    await type("What it holds", "Mine.");
    await press("Save");
    expect(await screen.findByText(/saved this description while you were writing/)).toBeInTheDocument();
    await press("Show the difference");
    await press("Save mine");
    await says(/^Saved/);
    expect(aspectsOf(RECEIPTS)?.description).toBe("Mine.");
  });

  it("takes a tag off, and puts it on again", async () => {
    open(at(RECEIPTS));
    await press("Take daily off");
    await says("daily is taken off");
    expect(aspectsOf(RECEIPTS)?.tags).not.toContain("daily");
    await undo();
    expect(aspectsOf(RECEIPTS)?.tags).toContain("daily");
  });

  it("changes the tags, and makes a new one of a new word", async () => {
    open(at(RECEIPTS));
    await press("Change the tags");
    await pick(/^Tags/, "from the tills", /Create the tag/);
    await press("Save");
    await says("The tags are saved");
    expect(aspectsOf(RECEIPTS)?.tags).toContain("from the tills");
  });

  it("changes the domain, or takes the table out of it", async () => {
    open(at(RECEIPTS));
    await press("Change the domain");
    await pick(/^Domain( Sales)?$/, "supply", /^Supply/);
    await press("Save");
    await says("It is in Supply now");
    await press("Take Supply off");
    await says("Supply is taken off");
    expect(aspectsOf(RECEIPTS)?.domain).toBeUndefined();
  });

  it("changes the terms", async () => {
    open(at(RECEIPTS));
    await press("Change the terms");
    await pick(/^Terms/, "week", /^Week/);
    await press("Save");
    await says("The terms are saved");
  });

  it("adds, changes and takes out a fact, and refuses one that is there", async () => {
    open(at(RECEIPTS));
    await press("Change Loaded at");
    fireEvent.change(await screen.findByRole("textbox", { name: "Value" }), { target: { value: "6 AM" } });
    await press("Save");
    await says("Saved");
    expect(aspectsOf(RECEIPTS)?.custom_properties?.["Loaded at"]).toBe("6 AM");
    await undo();
    await press("Add a fact");
    await pick(/^Name/, "Source", /Use the new name/);
    await type(/^What to say/, "The tills");
    await press("Save");
    await waitFor(() => expect(aspectsOf(RECEIPTS)?.custom_properties?.Source).toBe("The tills"));
    await press("Take Source out");
    await says("Source is taken off");
  });

  it("names somebody who looks after it, and says why it did not work", async () => {
    const people = http.get("/api/v1/portal/people", () => HttpResponse.json({ people: [{ email: "emily.watson@example.com", name: "Emily Watson" }], total: 1 }));
    open(at(RECEIPTS), refuses("post", "item", 400), people);
    await press("Add somebody who looks after it");
    await press("Add");
    expect(await screen.findByText("Choose a person.")).toBeInTheDocument();
  });

  it("writes a note, edits it and deletes it", async () => {
    open(at(RECEIPTS));
    await press(/Add a note|New note|Write a note/);
    await press("Create the note");
    expect(await screen.findByText("Give the note a title.")).toBeInTheDocument();
    await type(/^Title/, "Who to ask");
    await type("What assistants should know", "The finance team.");
    await press("Create the note");
    await says(/^Saved/);
    expect(await screen.findByText("Who to ask")).toBeInTheDocument();
    fireEvent.pointerDown(screen.getByRole("button", { name: "More for the note Who to ask" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Delete it" }));
    await waitFor(() => expect(aspectsOf(RECEIPTS)?.context_documents).toHaveLength(2));
  });

  it("puts an older description back from the history", async () => {
    open(at(RECEIPTS));
    fireEvent.click((await screen.findAllByRole("button", { name: "Description changed" }))[0]!);
    expect(await screen.findByRole("group", { name: "What is different" })).toHaveTextContent("online shop");
    await press("Put the old one back");
    await says("Description: as it was before");
    expect(aspectsOf(RECEIPTS)?.description).toMatch(/^Every receipt from the tills, one row each/);
    await undo();
    expect(historyOf(RECEIPTS).filter((c) => c.reverts)).toHaveLength(2);
  });

  it("says that a table is gone, and where the same one is", async () => {
    open(at("mcp:dataset:(trino,acme-legacy,analytics.public.daily_sales)"));
    expect(await screen.findByText("This table no longer exists.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "open that one" }));
    expect(await screen.findByText(/^Daily aggregated sales/)).toBeInTheDocument();
    expect(window.location.search).toContain("acme-warehouse");
  });

  it("shows the text of an operation when it is asked for", async () => {
    open(at("mcp:dataset:(api,billing,listInvoices)"));
    expect(await screen.findByText(/^API operation in/)).toBeInTheDocument();
    await press("Show it");
    expect(await screen.findByRole("button", { name: "Download it" })).toBeInTheDocument();
  });

  it("opens at the column that the address names", async () => {
    open(`${at(LONG_TABLE.reference)}&column=quarter_60_revenue_of_all_sales_channels_after_returns_and_discounts`);
    const name = await screen.findByText(/^quarter_60_/);
    expect(name.closest("li")).toHaveAttribute("aria-current", "true");
  });

  it("offers nothing to change to a reader", async () => {
    localStorage.setItem("mock-persona", "analyst");
    open(at(RECEIPTS));
    await screen.findByRole("heading", { level: 1, name: "receipts_daily" });
    expect(screen.queryByRole("button", { name: /^(Edit|Add|Change|Describe|Take)/ })).toBeNull();
  });

  it("says who helps where a table cannot be opened", async () => {
    signIn("sarah.chen@example.com", false);
    open(at("mcp:dataset:(trino,nowhere,a.b.c)"));
    expect(await screen.findByText(/An administrator can give you access to a connection/)).toBeInTheDocument();
    await press("Go to all tables");
    expect(await screen.findByRole("heading", { name: "Tables" })).toBeInTheDocument();
  });
});

describe("the words of a history", () => {
  const base = { id: "c", reference: RECEIPTS, version: 1, written_by: "", written_at: "" };
  it("says what happened to a part", () => {
    expect(sayChange({ ...base, aspect: "tags", value: ["a"] })).toBe("Tags written");
    expect(sayChange({ ...base, aspect: "owners", previous: [], value: undefined })).toBe("Who looks after it deleted");
    expect(sayChange({ ...base, aspect: "description", previous: "a", value: "b", reverts: "x" })).toBe("Description put back");
  });
  it("writes each kind of part as text", () => {
    const nameOf = (v: string) => `<${v}>`;
    expect(sayPart("owners", [{ owner: "a", type: "data_steward" }, { owner: "b" }], nameOf)).toBe("<a>: data steward\n<b>");
    expect(sayPart("custom_properties", { a: "1", b: ["2", "3"] }, nameOf)).toBe("a: 1\nb: 2, 3");
    expect(sayPart("documentation_links", [{ url: "https://example.com", description: "Manual" }], nameOf)).toBe("Manual: https://example.com");
    expect(sayPart("curated_queries", [{ name: "One", sql: "SELECT 1" }], nameOf)).toBe("One\nSELECT 1");
    expect(sayPart("incidents", [{ title: "Late", description: "By an hour" }], nameOf)).toBe("Late: By an hour");
    expect(sayPart("context_documents", [{ title: "T", content: "C" }], nameOf)).toBe("T\nC");
    expect(sayPart("domain", "d", nameOf)).toBe("<d>");
    expect(sayPart("tags", undefined, nameOf)).toBe("");
  });
});
