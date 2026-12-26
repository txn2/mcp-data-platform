import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DefinitionChange } from "@/api/portal/hooks/definitions";
import { hushToast, useToastState } from "@/lib/toast";
import { aspectsOf, catalogNow, findDefinition, usesOf } from "@/mocks/data/catalog";
import { tableOf } from "@/mocks/data/insights";
import { platformCatalogHandlers } from "@/mocks/handlers/catalog";
import { definitionHandlers } from "@/mocks/handlers/definitions";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { sayChange } from "./words";

vi.mock("@/components/MarkdownEditor", async () => (await import("@/test/plainEditor")).plainEditor);

const BASE = "/api/v1/portal/catalog";
const RETURNS = tableOf("retail.returns_by_store").reference;
const mentions = http.get("/api/v1/portal/knowledge-pages/backlinks", () => HttpResponse.json({ pages: [] }));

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

const open = (address: string, ...first: HttpHandler[]) => openKnowledge(`/knowledge/catalog${address}`, ...first, mentions, ...platformCatalogHandlers, ...definitionHandlers);
const one = (reference: string) => `?ref=${encodeURIComponent(reference)}`;
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const type = async (name: string | RegExp, value: string) => fireEvent.change(await screen.findByRole("textbox", { name }), { target: { value } });
const said = () => useToastState.getState().shown;
const says = (text: string | RegExp) => waitFor(() => expect(said()?.text).toMatch(text));
const undo = async () => {
  said()!.undo!();
  await waitFor(() => expect(said()?.text).toBe("Undone"));
};
const choose = async (menu: string | RegExp, item: string | RegExp) => {
  fireEvent.pointerDown(await screen.findByRole("button", { name: menu }), { button: 0, ctrlKey: false });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
};
const pick = async (field: RegExp, text: string, option: RegExp) => {
  const shut = screen.queryByRole("button", { name: field });
  if (shut) fireEvent.click(shut);
  const box = await screen.findByRole("combobox", { name: field });
  fireEvent.focus(box);
  fireEvent.change(box, { target: { value: text } });
  fireEvent.click(await screen.findByRole("option", { name: option }));
};
const title = (name: string) => screen.findByRole("heading", { level: 1, name });

describe("the lists", () => {
  it("shows the words from A to Z, with what they mean", async () => {
    open("/glossary");
    expect(await screen.findByRole("row", { name: /Net sales/ })).toHaveTextContent("Sales minus returns and discounts");
    expect(screen.queryByRole("row", { name: /Finance.*Revenue, billing/ })).toBeNull();
  });

  it("finds groups beside terms, and shows groups alone", async () => {
    open("/glossary?q=shoe");
    expect(await screen.findByRole("columnheader", { name: /Term or group/ })).toBeInTheDocument();
    await press("Groups");
    expect(window.location.search).toBe("?show=groups");
    expect(await screen.findByRole("row", { name: /In the store/ })).toBeInTheDocument();
    expect(screen.queryByRole("row", { name: /Net sales/ })).toBeNull();
  });

  it.each([["tags", "retuns", "1 table"], ["domains", "Finance", "2 tables"], ["data-products", "Sales by store", "2 tables"]])("shows %s", async (part, name, uses) => {
    localStorage.setItem("mock-persona", "analyst");
    open(`/${part}?q=${encodeURIComponent(name)}`);
    const row = await screen.findByRole("row", { name: new RegExp(name) });
    expect(row).toHaveTextContent(uses);
    expect(screen.queryByRole("button", { name: /^New/ })).toBeNull();
  });

  it("offers the first one where there are none, and only to those who write", async () => {
    const none = (writable: boolean) => http.get(`${BASE}/definitions/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, writable }));
    open("/tags", none(true));
    expect(await screen.findByText("There are no tags yet")).toBeInTheDocument();
    await press("New tag");
    expect(await title("New tag")).toBeInTheDocument();
    cleanup();
    open("/glossary?show=groups", none(false));
    expect(await screen.findByText("Someone who writes in the catalog can add the first one.")).toBeInTheDocument();
  });

  it("deletes one from its row, and brings it back", async () => {
    open("/tags?q=daily");
    await choose(/daily/, "Delete…");
    const asked = await screen.findByRole("alertdialog", { name: "Delete “daily”?" }).catch(() => screen.findByRole("dialog", { name: "Delete “daily”?" }));
    expect(asked).toHaveTextContent(/It is taken off \d+ tables\. The data stays as it is\. Its definition is deleted too\./);
    fireEvent.click(within(asked).getByRole("button", { name: "Delete the tag" }));
    await says("“daily” is deleted");
    expect(aspectsOf(RETURNS)?.tags).not.toContain("daily");
    await undo();
    expect(aspectsOf(RETURNS)?.tags).toContain("daily");
  });
});

describe("one definition", () => {
  it("says what it means, where it is, and that the word has another meaning", async () => {
    open(one("mcp:glossary_term:t4"));
    expect(await title("Return")).toBeInTheDocument();
    expect(screen.getByText(/^Something a customer brings/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Goods" })).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "In the store" })).toBeInTheDocument();
    const uses = await screen.findByRole("list", { name: "Tables and columns with this term" });
    expect(within(uses).getAllByRole("listitem")).toHaveLength(3);
    expect(within(uses).getByRole("link", { name: "receipts_daily" })).toHaveAttribute("href", expect.stringContaining("&column=reason"));
  });

  it("takes it off a column, and puts it on again", async () => {
    open(one("mcp:glossary_term:t4"));
    await press("Take it off receipts_daily, reason");
    await says("Taken off receipts_daily, reason");
    expect(usesOf(findDefinition("mcp:glossary_term:t4")!)).toHaveLength(2);
    await undo();
    expect(usesOf(findDefinition("mcp:glossary_term:t4")!)).toHaveLength(3);
  });

  it("puts a term on single columns of a table", async () => {
    open(one("mcp:glossary_term:t7"));
    await press("Add tables or columns");
    fireEvent.click(await screen.findByRole("radio", { name: "Single columns" }));
    await pick(/^Table/, "returns_by", /returns_by_store/);
    await pick(/^Columns/, "day", /^day/);
    await press("Add 1 column");
    await says("1 place added");
    expect(usesOf(findDefinition("mcp:glossary_term:t7")!).map((u) => u.column)).toEqual(["day"]);
  });

  it("moves a table from another domain, and sends it home again", async () => {
    open(one("mcp:domain:d2"));
    await press("Add tables");
    expect(await screen.findByText("A table that is in another domain moves here.")).toBeInTheDocument();
    await pick(/^Tables/, "returns_by", /returns_by_store/);
    await press("Add 1 table");
    await says("1 table added, and taken out of another domain");
    expect(aspectsOf(RETURNS)?.domain).toBe("mcp:domain:d2");
    await undo();
    expect(aspectsOf(RETURNS)?.domain).toBe("mcp:domain:d1");
  });

  it("puts a misspelt tag into the right one, and takes them apart again", async () => {
    open(one("mcp:tag:retuns"));
    await press("Put them together…");
    await press("Put them together");
    await says("“retuns” is now part of “returns”");
    expect(await title("returns")).toBeInTheDocument();
    expect(aspectsOf(RETURNS)?.tags).toContain("returns");
    await undo();
    expect(aspectsOf(RETURNS)?.tags).toContain("retuns");
  });

  it("moves a term into another group, and back", async () => {
    open(one("mcp:glossary_term:t3"));
    await choose("More for this term", "Move to another group…");
    await pick(/^Group/, "finance", /^Finance/);
    await press("Move");
    await says("Moved to “Finance”");
    expect(findDefinition("mcp:glossary_term:t3")?.parent).toBe("mcp:glossary_node:n1");
    await undo();
    expect(findDefinition("mcp:glossary_term:t3")?.parent).toBe("mcp:glossary_node:n3");
  });

  it("shows what is in a group, and what stays when it is deleted", async () => {
    open(one("mcp:glossary_node:n4"));
    const inside = await screen.findByRole("list", { name: "In this group" });
    expect(within(inside).getAllByRole("link").map((l) => l.textContent)).toEqual(["Shoes", "Return"]);
    await choose("More for this group", "Delete…");
    expect(await screen.findByText("What is in it stays: 2 entries move up to “In the store”. “Return” is then there twice.")).toBeInTheDocument();
  });

  it("finds one of many in a group, and shows the rest", async () => {
    open(one("mcp:glossary_node:n5"));
    await press("Show 4 more");
    expect(screen.getByRole("link", { name: "Shoe size 47" })).toBeInTheDocument();
    fireEvent.change(screen.getByRole("searchbox", { name: "Find among 14" }), { target: { value: "size 40" } });
    expect(within(screen.getByRole("list", { name: "In this group" })).getAllByRole("link")).toHaveLength(1);
    await press("New term in this group");
    expect(await screen.findByText(/It goes into the group “Shoes”/)).toBeInTheDocument();
  });

  it("puts an older meaning back, and takes a use back, from the history", async () => {
    open(one("mcp:glossary_term:t4"));
    await press("Meaning changed");
    await press("Put the old one back");
    await says("The old one is back");
    expect(aspectsOfDefinition("mcp:glossary_term:t4")).toBe("Everything that comes back.");
    await undo();
    expect(aspectsOfDefinition("mcp:glossary_term:t4")).toMatch(/^Something a customer/);
    await press("1 place added");
    await press("Take it off again");
    await says("It is as it was before");
    expect(usesOf(findDefinition("mcp:glossary_term:t4")!).map((u) => u.column)).not.toContain("amount");
  });

  it("says who helps with tables that cannot be opened", async () => {
    localStorage.setItem("mock-persona", "analyst");
    signIn("sarah.chen@example.com", false);
    open(one("mcp:domain:d3"));
    expect(await screen.findByText(/^2 more tables are on a connection you do not have access to\. An administrator/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^(Edit|Add|Take)/ })).toBeNull();
  });

  it("leaves the page as it is where a part of it does not load", async () => {
    const fails = http.get(`${BASE}/definition/history`, () => HttpResponse.json({ detail: "x" }, { status: 500 }));
    open(one("mcp:tag:certified"), fails);
    expect(await screen.findByText(/The history/)).toBeInTheDocument();
    expect(await title("certified")).toBeInTheDocument();
  });

  it("says that one is gone, and goes to the list", async () => {
    open(one("mcp:tag:nothing-has-it"));
    expect(await screen.findByText("It was deleted, or the address is not complete.")).toBeInTheDocument();
    await press("Go to all tags");
    expect(window.location.pathname).toBe("/knowledge/catalog/tags");
  });
});

const aspectsOfDefinition = (reference: string) => findDefinition(reference)?.aspects.description;

describe("writing one", () => {
  it("creates a term in its group, and takes it back", async () => {
    open("/glossary?new=term&in=mcp%3Aglossary_node%3An3");
    await press("Create the term");
    expect(await screen.findByText("Give the term a name.")).toBeInTheDocument();
    await type("Name", "Click and collect");
    await type("What it means", "Ordered on the website, and picked up in a store.");
    await press("Create the term");
    await says("The term is created. Assistants use it from now on");
    expect(await title("Click and collect")).toBeInTheDocument();
    const reference = new URLSearchParams(window.location.search).get("ref")!;
    expect(findDefinition(reference)?.parent).toBe("mcp:glossary_node:n3");
    await undo();
    expect(findDefinition(reference)).toBeUndefined();
  });

  it("refuses a name that is taken, and names the one that has it", async () => {
    open("/tags?new=tag");
    await type("Name", "Daily");
    expect(await screen.findByRole("link", { name: "“daily”" })).toBeInTheDocument();
    await press("Create the tag");
    expect(await screen.findByText(/This name is taken\. Choose another one/)).toBeInTheDocument();
  });

  it("renames a tag, follows its new address, and undoes it", async () => {
    open(one("mcp:tag:weekly"));
    await press("Write it");
    await type("Name", "each week");
    await type("What it means", "Loaded on Mondays.");
    await press("Save");
    await says(/^Saved/);
    expect(await title("each week")).toBeInTheDocument();
    await undo();
    expect(findDefinition("mcp:tag:weekly")?.aspects.description).toBeUndefined();
  });

  it("says before saving that a new name reaches tables the writer may not open", async () => {
    const tag = { reference: "mcp:tag:weekly", kind: "tag", id: "weekly", slug: "weekly", name: "weekly", aspects: {}, children: [], uses: [], uses_withheld: 3, more_uses: false, writable: true, declared: true, versions: {}, same_name: [], near: [], renamed_unseen: 3 };
    open(`${one("mcp:tag:weekly")}&edit=1`, http.get(`${BASE}/definition`, () => HttpResponse.json(tag)));
    await screen.findByRole("textbox", { name: "Name" });
    expect(screen.queryByText(/that you may not open/)).toBeNull();
    await type("Name", "each week");
    expect(screen.getByText("A new name also changes 3 tables and columns that you may not open.")).toBeInTheDocument();
  });

  it("names the group a term is in while it is edited", async () => {
    open(`${one("mcp:glossary_term:t4")}&edit=1`);
    expect(await screen.findByRole("button", { name: /^Group.*In the store/ })).toBeInTheDocument();
  });

  it("leaves everything as it was when nothing changed", async () => {
    const sent = open(one("mcp:tag:key"));
    await press("Edit");
    await press("Save");
    expect(await screen.findByRole("button", { name: "Edit" })).toBeInTheDocument();
    expect(sent.some((r) => r.method === "PUT")).toBe(false);
  });
});

describe("the words of a history", () => {
  const change = (c: Partial<DefinitionChange>) => ({ what: "uses", written_by: "", written_at: "", ...c }) as DefinitionChange;
  const place = { reference: "r", name: "t" };
  it.each([
    [change({ added: [place, place] }), false, "2 places added"],
    [change({ removed: [place] }), true, "1 table taken out"],
    [change({ removed: [place] }), false, "1 place taken off"],
    [change({ added: [place], removed: [place] }), true, "Tables changed"],
    [change({ added: [place], removed: [place] }), false, "Where it is used changed"],
    [change({ hidden: 2 }), true, "Changed on 2 tables that you cannot open"],
    [change({ what: "merged", merged: { name: "a", back: true, changed: 1, same: 0 } }), false, "“a” was taken out again"],
    [change({ what: "parent", value: "g" }), false, "Group written"],
    [change({ what: "name", previous: "a", value: "b", reverts: "x" }), false, "Name put back"],
  ])("says what happened", (c, tables, text) => expect(sayChange(c, tables)).toBe(text));
});
