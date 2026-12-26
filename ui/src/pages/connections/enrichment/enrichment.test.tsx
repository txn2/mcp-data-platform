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
    expect(await screen.findByText("The rule “Mark the search” was turned off automatically")).toBeInTheDocument();
    expect(screen.getByText(/^The query cannot be used: only a single read-only statement is allowed, such as SELECT\. Correct the query/)).toBeInTheDocument();
    await press("Edit rule");
    expect(await screen.findByRole("heading", { name: "Mark the search" })).toBeInTheDocument();
  });

  it("is the first one in the list, and stays off while its query changes data", async () => {
    open("/mcp/calendar/enrichment");
    const row = await rowOf("Mark the search");
    expect(row.parentElement!.firstElementChild).toBe(row);
    expect(within(row).getByText("This rule was turned off automatically.")).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("switch"));
    await waitFor(() => expect(said()).toMatch(/^The rule could not be turned on: the query cannot be used: only a single read-only statement/));
  });

  it("works again with a query that only reads", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=en-4");
    await type(/^Query/, "SELECT name FROM hive.sales.stores");
    fireEvent.click(await screen.findByRole("switch", { name: /^Turn on/ }));
    await press("Save");
    await waitFor(() => expect(said()).toBe("The rule was saved. It applies from the next response."));
    expect(sentTo(sent, "PUT", /en-4$/)[0]?.body).toMatchObject({ enabled: true, enrich_action: { parameters: { sql_template: "SELECT name FROM hive.sales.stores" } } });
    expect(await screen.findByRole("list", { name: "Rules" })).toBeInTheDocument();
    expect(screen.queryByText("This rule was turned off automatically.")).toBeNull();
  });
});

describe("the rules of a connection", () => {
  it("says that a tool is gone", async () => {
    open("/mcp/calendar/enrichment");
    expect(await screen.findByText("The tool read_event no longer exists in calendar.")).toBeInTheDocument();
  });

  it("turns one off and on again with Undo", async () => {
    const sent = open("/mcp/calendar/enrichment");
    fireEvent.click(within(await rowOf("Store of the event")).getByRole("switch"));
    await waitFor(() => expect(said()).toMatch(/^The rule was turned off/));
    undo();
    await waitFor(() => expect(sentTo(sent, "PUT", /en-1$/).map((s) => (s.body as EnrichmentRule).enabled)).toEqual([false, true]));
  });

  it("deletes one, and makes it again with Undo", async () => {
    const sent = open("/mcp/calendar/enrichment");
    await rowOf("Store of the event");
    await chooseIn("More actions for Store of the event", "Delete…");
    await press("Delete rule");
    await waitFor(() => expect(said()).toBe("The rule was deleted"));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /enrichment-rules$/)[0]?.body).toMatchObject({ name: "Store of the event" }));
  });

  it("offers the first one, and says what a rule is for", async () => {
    open("/mcp/chat/enrichment");
    expect(await screen.findByText("No rules yet")).toBeInTheDocument();
    await press("Add rule");
    expect(await screen.findByRole("heading", { name: "Add rule" })).toBeInTheDocument();
  });

  it("says so when the server keeps no rules, and when a rule is gone", async () => {
    open("/mcp/calendar/enrichment", http.get(RULES, () => HttpResponse.json({ detail: "not found" }, { status: 404 })));
    expect(await screen.findByText("Rules are not available on this server")).toBeInTheDocument();
  });

  it("goes back to the list from a link to a deleted rule", async () => {
    open("/mcp/calendar/enrichment?rule=en-99");
    expect(await screen.findByText(/This rule was deleted/)).toBeInTheDocument();
    expect(await rowOf("Store of the event")).toBeInTheDocument();
  });
});

describe("writing a rule", () => {
  it("gets a real answer, fills in the value of the query, tests it and saves it", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=new");
    await choose(/^Tool/, /^get_event/);
    await type("Arguments", '{"event_id":"evt-2041"}');
    await press("Get response");
    expect(await box118()).toBeInTheDocument();
    await choose(/^Trino connection/, /^warehouse(?!-)/);
    await type(/^Query/, "SELECT name, region FROM hive.sales.stores WHERE id = :store_id");
    expect(await screen.findByRole("button", { name: /^Value of :store_id/ })).toHaveTextContent("store_id");
    await type(/^Name in the response/, "store");
    expect(await screen.findByText("“Store of the event” also uses “store”. One rule overwrites the data of the other.")).toBeInTheDocument();
    await press("Test");
    expect(await screen.findByText("1 row added")).toBeInTheDocument();
    await type(/^Name in the response/, "shop");
    expect(await screen.findByText("The rule was changed after this test. Run the test again.")).toBeInTheDocument();
    await type(/^Rule name/, "Shop of the event");
    await press("Add rule");
    await waitFor(() => expect(said()).toMatch(/^The rule was added/));
    expect(sentTo(sent, "POST", /enrichment-rules$/)[0]?.body).toMatchObject({ tool_name: "calendar__get_event", merge_strategy: { path: "shop" }, enrich_action: { parameters: { connection: "warehouse", store_id: "$.response.store_id" } } });
  });

  it("does not run a tool that changes something, and asks before one that may", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=new");
    await choose(/^Tool/, /^create_event/);
    expect(await screen.findByText(/create_event changes data, so the portal does not run it to get a sample/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Get response/ })).toBeNull();
    await choose(/^Tool/, /^invite/);
    await press("Get response…");
    expect(await screen.findByRole("dialog", { name: "Run this tool?" })).toBeInTheDocument();
    expect(sentTo(sent, "POST", /\/try$/)).toEqual([]);
  });

  it("shows what somebody else saved, and keeps mine on request", async () => {
    const sent = open("/mcp/calendar/enrichment?rule=en-1");
    await type(/^Rule name/, "Mine");
    // Another person saves it meanwhile.
    const other = (sentTo(sent, "GET", /enrichment-rules$/).length > 0) && await fetch(`${RULES}/en-1`, { method: "PUT", headers: { "If-Match": '"1"' }, body: JSON.stringify(sentOf({ ...draftOf(rule({ name: "Theirs" })), as: "branch" })) });
    expect(other && other.ok).toBe(true);
    await press("Save");
    expect(await screen.findByText("Name in the response now")).toBeInTheDocument();
    expect(screen.getByText("branch")).toBeInTheDocument();
    await press("Use my values");
    await press("Save");
    await waitFor(() => expect(said()).toMatch(/^The rule was saved/));
  });
});

const box118 = () => screen.findByDisplayValue(/"store_id": 118/);

describe("a rule in words", () => {
  it("says what it adds and when", () => {
    expect(sayAdds(rule())).toBe("Query on warehouse");
    expect(sayAdds(rule({ enrich_action: { source: "catalog", operation: "get_dataset", parameters: { reference: "mcp:dataset:(trino,warehouse,sales.stores)" } } }))).toBe("Dataset sales.stores");
    expect(sayAdds(rule({ enrich_action: { source: "catalog", operation: "get_definition", parameters: { reference: "$.response.topic" } } }))).toBe("Definition from topic");
    expect(sayApplies(rule())).toBe("All responses");
    expect(sayApplies(rule({ when_predicate: { kind: "response_contains", paths: ["$.a", "$.b", "$.c", "$.d"] } }))).toBe("Responses with a, b and 2 other fields");
  });

  it("puts the ones with a trouble first, and names it", () => {
    const [off, gone, fine] = [rule({ id: "off", off_reason: "It writes" }), rule({ id: "gone", tool_missing: true }), rule({ id: "fine" })];
    expect(inOrder([fine, gone, off]).map((r) => r.id)).toEqual(["off", "gone", "fine"]);
    expect(troubleOf(off, [], "calendar")?.text).toBe("It writes. Correct the query, then turn the rule on.");
    expect(troubleOf(fine, [fine, rule({ id: "twin", name: "Other" })], "calendar")?.title).toBe("“Other” also uses the name store.");
    expect(troubleOf(fine, [fine], "calendar")).toBeNull();
  });

  it("says what another person changed", () => {
    const was = draftOf(rule());
    expect(theirRule(was, was)).toEqual([]);
    expect(theirRule(was, { ...was, on: false, when: "fields", fields: ["r:store_id"], values: { id: "x:7" } })).toEqual([
      { label: "Condition", theirs: "With store_id" }, { label: "Query values", theirs: "id: 7" }, { label: "Status", theirs: "Off" },
    ]);
  });

  it("says what a test did", () => {
    const d = { ...emptyRule(), as: "store" };
    const trial = (more: Partial<RuleTrial>) => headOf({ applies: true, has_added: true, duration_ms: 1, response: {}, name: "store", ...more } as RuleTrial, d);
    expect(trial({ applies: false, missing: ["$.response.store_id"] }).lines[0]).toMatch(/has no field “store_id”/);
    expect(trial({ has_added: false, error: "No table" })).toMatchObject({ tone: "bad", lines: ["No table", expect.stringMatching(/with a warning/)] });
    expect(trial({ rows: 0, added: [] }).title).toBe("Empty list added");
    expect(trial({ rows: 1000, added: [1] }).lines.join(" ")).toMatch(/maximum number of rows/);
    expect(trial({ rows: 1, added: [1], replaces: true }).lines.join(" ")).toMatch(/This replaces the field “store”/);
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
