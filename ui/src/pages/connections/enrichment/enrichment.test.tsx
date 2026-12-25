import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import type { EnrichmentRule, RuleTrial } from "@/api/admin/hooks/enrichmentRules";
import { choose, chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { open, startWithMocks } from "../testConnections";
import { draftOf, emptyRule, sentOf, theirRule } from "./draft";
import { flat, fromParameter, namesIn, pathOf, toParameter, valueAt } from "./fields";
import { headOf } from "./RuleResult";
import { inOrder, sayAdds, sayApplies, troubleOf } from "./words";

startWithMocks();

const RULES = "/api/v1/admin/gateway/connections/calendar/enrichment-rules";
const rowOf = async (name: string) => (await screen.findByRole("link", { name })).closest("li") as HTMLElement;
const rule = (more: Partial<EnrichmentRule> = {}): EnrichmentRule => ({
  id: "r1", name: "Store", tool_name: "calendar__get_event", description: "", enabled: true, version: "1",
  when_predicate: { kind: "always" }, enrich_action: { source: "trino", operation: "query", parameters: { connection: "warehouse", sql_template: "SELECT 1 WHERE id = :id", id: "$.response.store_id" } }, merge_strategy: { kind: "path", path: "store" }, ...more,
} as EnrichmentRule);

describe("a rule that the upgrade turned off", () => {
  it("is said on the connection, with the reason and the way to correct it", async () => {
    open("/mcp/calendar");
    expect(await screen.findByText("The portal turned off the rule “Mark the search”")).toBeInTheDocument();
    expect(screen.getByText(/does more than read, and a rule may only read\. Correct the query/)).toBeInTheDocument();
    await press("Correct it");
    expect(await screen.findByRole("heading", { name: "Mark the search" })).toBeInTheDocument();
  });

  it("is the first one in the list, and stays off while its query changes data", async () => {
    open("/mcp/calendar/enrichment");
    const row = await rowOf("Mark the search");
    expect(row.parentElement!.firstElementChild).toBe(row);
    expect(within(row).getByText("The portal turned this rule off.")).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("switch"));
    await waitFor(() => expect(said()).toMatch(/^It is still off: .*does more than read/));
  });

  it("works again with a query that only reads", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=en-4");
    await type(/^Query/, "SELECT name FROM hive.sales.stores");
    fireEvent.click(await screen.findByRole("switch", { name: /^Turn it on/ }));
    await press("Save");
    await waitFor(() => expect(said()).toBe("The rule is saved. It works from the next answer on."));
    expect(sentTo(sent, "PUT", /en-4$/)[0]?.body).toMatchObject({ enabled: true, enrich_action: { parameters: { sql_template: "SELECT name FROM hive.sales.stores" } } });
    expect(await screen.findByRole("list", { name: "Rules" })).toBeInTheDocument();
    expect(screen.queryByText("The portal turned this rule off.")).toBeNull();
  });
});

describe("the rules of a connection", () => {
  it("says that a tool is gone", async () => {
    open("/mcp/calendar/enrichment");
    expect(await screen.findByText("calendar has no tool read_event any more.")).toBeInTheDocument();
  });

  it("turns one off and on again with Undo", async () => {
    const sent = open("/mcp/calendar/enrichment");
    fireEvent.click(within(await rowOf("Store of the event")).getByRole("switch"));
    await waitFor(() => expect(said()).toMatch(/^The rule is off/));
    undo();
    await waitFor(() => expect(sentTo(sent, "PUT", /en-1$/).map((s) => (s.body as EnrichmentRule).enabled)).toEqual([false, true]));
  });

  it("deletes one, and makes it again with Undo", async () => {
    const sent = open("/mcp/calendar/enrichment");
    await rowOf("Store of the event");
    await chooseIn("More for Store of the event", "Delete…");
    await press("Delete the rule");
    await waitFor(() => expect(said()).toBe("The rule is deleted"));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /enrichment-rules$/)[0]?.body).toMatchObject({ name: "Store of the event" }));
  });

  it("offers the first one, and says what a rule is for", async () => {
    open("/mcp/chat/enrichment");
    expect(await screen.findByText("Nothing is added to the answers of this connection")).toBeInTheDocument();
    await press("Add a rule");
    expect(await screen.findByRole("heading", { name: "New rule" })).toBeInTheDocument();
  });

  it("says so when the server keeps no rules, and when a rule is gone", async () => {
    open("/mcp/calendar/enrichment", http.get(RULES, () => HttpResponse.json({ detail: "not found" }, { status: 404 })));
    expect(await screen.findByText("There are no rules on this server")).toBeInTheDocument();
  });

  it("goes back to the list from a link to a deleted rule", async () => {
    open("/mcp/calendar/enrichment?rule=en-99");
    expect(await screen.findByText(/This rule is not there any more/)).toBeInTheDocument();
    expect(await rowOf("Store of the event")).toBeInTheDocument();
  });
});

describe("writing a rule", () => {
  it("gets a real answer, fills in the value of the query, tests it and saves it", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=new");
    await choose(/^Tool/, /^get_event/);
    await type("Arguments", '{"event_id":"evt-2041"}');
    await press("Get an answer");
    expect(await box118()).toBeInTheDocument();
    await choose(/^Trino connection/, /^warehouse(?!-)/);
    await type(/^Query/, "SELECT name, region FROM hive.sales.stores WHERE id = :store_id");
    expect(await screen.findByRole("button", { name: /^Value of :store_id/ })).toHaveTextContent("store_id");
    await type(/^Name in the answer/, "store");
    expect(await screen.findByText("“Store of the event” uses “store” too. One of them replaces what the other one added.")).toBeInTheDocument();
    await press("Test");
    expect(await screen.findByText("1 row added")).toBeInTheDocument();
    await type(/^Name in the answer/, "shop");
    expect(await screen.findByText("Something was changed since this test. Test it again.")).toBeInTheDocument();
    await type(/^Name of the rule/, "Shop of the event");
    await press("Add rule");
    await waitFor(() => expect(said()).toMatch(/^The rule is added/));
    expect(sentTo(sent, "POST", /enrichment-rules$/)[0]?.body).toMatchObject({ tool_name: "calendar__get_event", merge_strategy: { path: "shop" }, enrich_action: { parameters: { connection: "warehouse", store_id: "$.response.store_id" } } });
  });

  it("does not run a tool that changes something, and asks before one that may", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=new");
    await choose(/^Tool/, /^create_event/);
    expect(await screen.findByText(/create_event changes something, so the portal does not run it/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Get an answer/ })).toBeNull();
    await choose(/^Tool/, /^invite/);
    await press("Get an answer…");
    expect(await screen.findByRole("dialog", { name: "Run this tool?" })).toBeInTheDocument();
    expect(sentTo(sent, "POST", /\/try$/)).toEqual([]);
  });

  it("shows what somebody else saved, and keeps mine on request", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=en-1");
    await type(/^Name of the rule/, "Mine");
    // Another person saves it meanwhile.
    const other = (sentTo(sent, "GET", /enrichment-rules$/).length > 0) && await fetch(`${RULES}/en-1`, { method: "PUT", headers: { "If-Match": '"1"' }, body: JSON.stringify(sentOf({ ...draftOf(rule({ name: "Theirs" })), as: "branch" })) });
    expect(other && other.ok).toBe(true);
    await press("Save");
    expect(await screen.findByText("Name in the answer now")).toBeInTheDocument();
    expect(screen.getByText("branch")).toBeInTheDocument();
    await press("Keep mine");
    await press("Save");
    await waitFor(() => expect(said()).toMatch(/^The rule is saved/));
  });
});

const box118 = () => screen.findByDisplayValue(/"store_id": 118/);

describe("a rule in words", () => {
  it("says what it adds and when", () => {
    expect(sayAdds(rule())).toBe("A query on warehouse");
    expect(sayAdds(rule({ enrich_action: { source: "catalog", operation: "get_dataset", parameters: { reference: "mcp:dataset:(trino,warehouse,sales.stores)" } } }))).toBe("The dataset sales.stores");
    expect(sayAdds(rule({ enrich_action: { source: "catalog", operation: "get_definition", parameters: { reference: "$.response.topic" } } }))).toBe("The definition that topic names");
    expect(sayApplies(rule())).toBe("Every answer");
    expect(sayApplies(rule({ when_predicate: { kind: "response_contains", paths: ["$.a", "$.b", "$.c", "$.d"] } }))).toBe("Answers with a, b and 2 other fields");
  });

  it("puts the ones with a trouble first, and names it", () => {
    const [off, gone, fine] = [rule({ id: "off", off_reason: "It writes" }), rule({ id: "gone", tool_missing: true }), rule({ id: "fine" })];
    expect(inOrder([fine, gone, off]).map((r) => r.id)).toEqual(["off", "gone", "fine"]);
    expect(troubleOf(off, [], "calendar")?.text).toBe("It writes. Correct the query, then turn the rule on.");
    expect(troubleOf(fine, [fine, rule({ id: "twin", name: "Other" })], "calendar")?.title).toBe("“Other” uses the name store too.");
    expect(troubleOf(fine, [fine], "calendar")).toBeNull();
  });

  it("says what another person changed", () => {
    const was = draftOf(rule());
    expect(theirRule(was, was)).toEqual([]);
    expect(theirRule(was, { ...was, on: false, when: "fields", fields: ["r:store_id"], values: { id: "x:7" } })).toEqual([
      { label: "When it applies", theirs: "With store_id" }, { label: "Values of the query", theirs: "id: 7" }, { label: "Turn it on", theirs: "Off" },
    ]);
  });

  it("says what a test did", () => {
    const d = { ...emptyRule(), as: "store" };
    const trial = (more: Partial<RuleTrial>) => headOf({ applies: true, has_added: true, duration_ms: 1, response: {}, name: "store", ...more } as RuleTrial, d);
    expect(trial({ applies: false, missing: ["$.response.store_id"] }).lines[0]).toMatch(/has no field “store_id”/);
    expect(trial({ has_added: false, error: "No table" })).toMatchObject({ tone: "bad", lines: ["No table", expect.stringMatching(/with a warning/)] });
    expect(trial({ rows: 0, added: [] }).title).toBe("An empty list is added");
    expect(trial({ rows: 1000, added: [1] }).lines.join(" ")).toMatch(/the most that can be added/);
    expect(trial({ rows: 1, added: [1], replaces: true }).lines.join(" ")).toMatch(/It replaces “store”/);
  });

  it("reads fields and values", () => {
    expect(flat({ a: { b: 1 }, c: [{ d: 2 }], e: [] }).map(([path]) => path)).toEqual(["a", "a.b", "c", "c[0].d", "e"]);
    expect(valueAt({ c: [{ d: 2 }] }, "c[0].d")).toBe(2);
    expect([pathOf("$.response.store.id"), pathOf("store id"), pathOf("a..b")]).toEqual(["store.id", "", ""]);
    expect(["r:a.b", "a:id", "u:email", "x:12", 'x:"12"', "x:north"].map(toParameter)).toEqual(["$.response.a.b", "$.args.id", "$.user.email", 12, "12", "north"]);
    expect(["$.response.a.b", 12, "12", "north", true].map(fromParameter)).toEqual(["r:a.b", "x:12", 'x:"12"', "x:north", "x:true"]);
    expect(namesIn("SELECT ':no' , a::int -- :no\nFROM t WHERE b = :yes AND c = :yes /* :no */")).toEqual(["yes"]);
  });
});
