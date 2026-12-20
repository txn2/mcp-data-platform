import { describe, expect, it } from "vitest";
import type { AttributeDefinition, AttributeGroup, AttributeType, AttributeView } from "@/api/portal/hooks/attributes";
import { compareValues, formatDay, refusalText, shownValue, workPath } from "./attributeFormat";
import { groupChanges, heldEntries, newEntry, refusedAttribute, sentEntries } from "./attributeDraft";
import { parseTerm, rememberValue, termText, withAttributeParam, withTerm } from "./attributeTerms";
import { opsOf } from "./AttributeTermForm";
import { columnsOf } from "./ListedAttributes";

const view = (type: AttributeType, over: Partial<AttributeView> = {}): AttributeView => ({ key: "a", label: "A", type, visibility: "readers", values: [], ...over });
const defined = (type: AttributeType, over: Partial<AttributeDefinition> = {}): AttributeDefinition => ({ id: "atr_a", key: "a", label: "Due", type, visibility: "readers", ...over });
const group = (...attributes: AttributeDefinition[]): AttributeGroup => ({ id: "agr_g", key: "g", label: "G", description: "", visibility: "readers", kinds: ["project"], on_every_project: false, attributes });

describe("the address of all work with a value", () => {
  it("names a plain value by its text and an option by its key", () => {
    expect(workPath("g", view("text"), { id: "atv_1", text: "ACME 2041" })).toBe("/attributes/g/a/ACME%202041");
    expect(workPath("g", view("choice"), { id: "atv_1", text: "Standard", value: "standard" })).toBe("/attributes/g/a/standard");
  });

  it.each<[string, AttributeView, string]>([
    ["an email", view("email"), "priya@example.com"],
    ["a phone number", view("phone"), "+1 310 555 0142"],
    ["a person", view("person"), "priya@example.com"],
    ["a managers-only value", view("money", { visibility: "managers" }), "185.00 USD"],
    ["a value with a slash", view("text"), "a/b"],
    ["a value read like an id", view("text"), "atv_9"],
    ["a very long value", view("text"), "x".repeat(121)],
  ])("names %s by id", (_what, v, text) => {
    const path = workPath("g", v, { id: "atv_7", text });
    expect(path).toBe("/attributes/g/a/atv_7");
    expect(workPath("g", v, { text })).toBeUndefined();
  });

  it("has none for a long text or a connection that cannot be seen", () => {
    expect(workPath("g", view("long_text"), { id: "atv_1", text: "notes" })).toBeUndefined();
    expect(workPath("g", view("connection"), { hidden: true })).toBeUndefined();
  });
});

describe("values as they read and sort", () => {
  it("shows a day, a retired option and a hidden connection", () => {
    expect(formatDay("2026-11-03")).toBe("Nov 3, 2026");
    expect(shownValue("choice", { text: "Gold", retired: true })).toBe("Gold (retired)");
    expect(shownValue("connection", { hidden: true })).toBe("A connection you cannot see");
  });

  it("sorts money by its amount and keeps an item with none last both ways", () => {
    const money = (amount: string) => view("money", { values: [{ value: { amount, currency: "USD" }, text: `${amount} USD` }] });
    const list = [undefined, money("90"), money("1200")];
    expect([...list].sort((a, b) => compareValues(a, b, true))).toEqual([list[1], list[2], list[0]]);
    expect([...list].sort((a, b) => compareValues(a, b, false))).toEqual([list[2], list[1], list[0]]);
  });

  it("leaves the part of a refusal written for an agent out", () => {
    expect(refusalText(new Error('"x" is not an attribute you can filter by; manage_project command=attributes lists them'), "")).toBe('"x" is not an attribute you can filter by');
    expect(refusalText("nothing", "Try again.")).toBe("Try again.");
  });
});

describe("what a save sends", () => {
  it("sends the touched attributes, and null for one that was emptied", () => {
    const g = { key: "g", label: "G", held: 1, attributes: [view("text"), view("date", { key: "d" }), view("number", { key: "n" })] };
    expect(groupChanges(g, { "g.a": [newEntry("", "")], "g.n": [newEntry("", "4")] })).toEqual({ g: { a: null, n: expect.anything() } });
  });

  it("sends an amount with its currency and a yes or no as one", () => {
    expect(sentEntries(view("money"), [newEntry("USD", "185")])).toEqual({ amount: "185", currency: "USD" });
    expect(sentEntries(view("yes_no"), [newEntry("", "no")])).toBe(false);
  });

  it("reads a held value back without its unit", () => {
    expect(heldEntries(view("number", { unit: "%", values: [{ value: 32, text: "32 %" }] }))[0]!.text).toBe("32");
  });

  it("finds the attribute a refusal names, the longest label first", () => {
    const g = { attributes: [view("email", { key: "email", label: "Email" }), view("email", { key: "address", label: "Email address" })] };
    expect(refusedAttribute("Email address: write one address", g)).toBe("address");
    expect(refusedAttribute("the project is archived", g)).toBeUndefined();
  });
});

describe("a filter in words and in the address", () => {
  const groups = [group(defined("date"), defined("choice", { key: "level", label: "Service level", options: [{ key: "standard", label: "Standard", aliases: [] }, { key: "retainer", label: "Retainer", aliases: [] }] }), defined("number", { key: "n", label: "Hours" }))];
  const text = (t: string) => termText(parseTerm(t), groups);

  it("reads as a sentence for every comparison", () => {
    expect(text("g.level:is:standard|retainer")).toBe("Service level is Standard or Retainer");
    expect(text("g.a:between:2026-11-01..2026-11-30")).toBe("Due is between Nov 1, 2026 and Nov 30, 2026");
    expect(text("g.a:between:..2026-11-30")).toBe("Due is on or before Nov 30, 2026");
    expect(text("g.n:between:4..")).toBe("Hours is 4 or more");
    expect(text("g.a:before:2026-11-01")).toBe("Due is before Nov 1, 2026");
    expect(text("g.n:after:4")).toBe("Hours is more than 4");
    expect(text("g.n:set")).toBe("Hours is set");
    expect(text("g.n:not_set")).toBe("Hours is not set");
  });

  it("reads one named by id as what was typed, what it found, or one value", () => {
    expect(text("g.n:id:atv_5")).toBe("Hours is one value");
    expect(termText(parseTerm("g.n:id:atv_5"), groups, { x: [{ attribute: "g.n", label: "Hours", text: "8" }] })).toBe("Hours is 8");
    rememberValue("atv_5", "9");
    expect(text("g.n:id:atv_5")).toBe("Hours is 9");
  });

  it("does not name an attribute the reader cannot filter by", () => {
    expect(text("g.rate:is:4")).toBe("A filter you can't use");
  });

  it("takes the place of the one on the same attribute and leaves the rest of the address", () => {
    expect(withTerm(["g.a:set", "g.n:set"], { attribute: "g.a", op: "not_set", value: "" })).toEqual(["g.a:not_set", "g.n:set"]);
    expect(withAttributeParam("?project=prj_1&attr=g.a:set", ["g.n:is:4"])).toBe("?project=prj_1&attr=g.n%3Ais%3A4");
    expect(withAttributeParam("?attr=g.a:set", [])).toBe("");
  });

  it("offers only whole values for what an address never holds", () => {
    for (const type of ["email", "phone", "person"] as const) expect(opsOf(defined(type))).toEqual(["is", "set", "not_set"]);
    expect(opsOf(defined("money", { visibility: "managers" }))).toEqual(["is", "set", "not_set"]);
    expect(opsOf(defined("long_text", { visibility: "managers" }))).toEqual(["set", "not_set"]);
    expect(opsOf(defined("text"))).toContain("contains");
  });
});

describe("a list's attribute columns", () => {
  it("shows what is marked for lists and held, and what is filtered by", () => {
    const groups = [group(defined("text", { show_in_lists: true }), defined("date", { key: "d", show_in_lists: true }), defined("text", { key: "x" }))];
    const values = { one: [{ key: "g", label: "G", held: 1, attributes: [view("text", { values: [{ text: "v" }] }), view("text", { key: "x", values: [{ text: "w" }] })] }] };
    expect(columnsOf(groups, values, []).map((c) => c.ref)).toEqual(["g.a"]);
    expect(columnsOf(groups, values, ["g.x"]).map((c) => c.ref)).toEqual(["g.a", "g.x"]);
  });
});
