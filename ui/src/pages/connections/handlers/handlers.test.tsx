import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { connectionHandlerStore } from "@/mocks/data/connectionHandlerStore";
import { choose, chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { open, startWithMocks } from "../testConnections";
import { approvalOf, argsOf, choiceOf, conditionOf, draftOf, missingIn, readList, sentOf } from "./draft";
import { sayCannot, sayConditions, sayFailed, sayLast, sayProtected, sayWho, someOf } from "./words";

startWithMocks();

const rowOf = async (name: string) => (await screen.findByRole("switch", { name: `Turn ${name} on or off` })).closest("li") as HTMLElement;
const one = (id: string) => connectionHandlerStore.one(id)!;

describe("the handlers of a connection", () => {
  it("shows what each kind does, and which one needs a look", async () => {
    open("/api/shop/handlers");
    expect(within(await rowOf("No deletions at night")).getByText("Version 4 is waiting for approval.")).toBeInTheDocument();
    expect(within(await rowOf("Check refunds")).getByText("2 failures in the last 24 hours.")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Transforms" })).toBeInTheDocument();
  });

  it("asks before a policy is turned off, and says what then goes through", async () => {
    const sent = open("/api/shop/handlers");
    fireEvent.click(within(await rowOf("Check refunds")).getByRole("switch"));
    const asked = await screen.findByRole("dialog", { name: "Turn off this policy?" });
    expect(within(asked).getByText(/calls that it would reject or hold are sent/)).toBeInTheDocument();
    fireEvent.click(within(asked).getByRole("button", { name: "Turn off" }));
    await waitFor(() => expect(said()).toBe("The policy was turned off"));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /conh-1\/enable$/)).toHaveLength(1));
  });

  it("moves a transform, and says where it runs", async () => {
    const sent = open("/api/shop/handlers");
    await press("Move Hide phone numbers down");
    await waitFor(() => expect(said()).toBe("“Hide phone numbers” now runs last"));
    expect(sentTo(sent, "PUT", /order$/)[0]?.body).toEqual({ ids: ["conh-4", "conh-3"] });
  });

  it("approves a version with a clear word about whose rights it has", async () => {
    open("/api/shop/handlers");
    await press("Approve version 4…");
    expect(await screen.findByText("The version then runs with your permissions,")).toBeInTheDocument();
    await press("Approve");
    await waitFor(() => expect(said()).toMatch(/^Version 4 was approved/));
  });

  it("approves only the version that was shown, and shows what a newer one changed first", async () => {
    const sent = open("/api/shop/handlers");
    await press("Approve version 4…");
    connectionHandlerStore.saveVersion("conh-night");
    await press("Approve");
    expect(await screen.findByText(/There is a version 5 now/)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "What version 5 changed" })).toBeInTheDocument();
    expect(one("conh-2")).toMatchObject({ running_version: 3 });
    await press("Approve version 5");
    await waitFor(() => expect(said()).toMatch(/^Version 5 was approved/));
    expect(sentTo(sent, "PUT", /conh-2$/).map((s) => s.body)).toEqual([{ approve: true, version: 4 }, { approve: true, version: 5 }]);
  });

  it("asks again in the form when a newer version was saved meanwhile", async () => {
    const sent = open("/api/shop/handlers");
    await rowOf("No deletions at night");
    await chooseIn("More actions for No deletions at night", "Edit…");
    fireEvent.click(await screen.findByRole("checkbox", { name: /^Approve version 4/ }));
    connectionHandlerStore.saveVersion("conh-night");
    await press("Save");
    expect(await screen.findByText(/There is a version 5 now/)).toBeInTheDocument();
    const again = await screen.findByRole("checkbox", { name: /^Approve version 5/ });
    expect(again).not.toBeChecked();
    expect(await screen.findByRole("heading", { name: "What version 5 changed" })).toBeInTheDocument();
    await waitFor(() => expect(again).toBeEnabled());
    fireEvent.click(again);
    await press("Save");
    await waitFor(() => expect(said()).toMatch(/^The changes were saved/));
    expect(sentTo(sent, "PUT", /conh-2$/).map((s) => s.body)).toMatchObject([{ approve: true, version: 4 }, { approve: true, version: 5 }]);
  });

  it("does not write over what a colleague saved meanwhile", async () => {
    const sent = open("/api/shop/handlers");
    await rowOf("No deletions at night");
    const change = async () => {
      await chooseIn("More actions for No deletions at night", "Edit…");
      await screen.findByRole("button", { name: "Save" });
      connectionHandlerStore.change(one("conh-2"), { timeout_ms: 7000 });
      await press("Save");
      return within((await screen.findByRole("button", { name: "Use my values" })).closest<HTMLElement>("[data-slot=saved-first]")!);
    };
    const first = await change();
    expect(first.getByText("Timeout now")).toBeInTheDocument();
    expect(first.getByText("7 seconds")).toBeInTheDocument();
    expect(one("conh-2").timeout_ms).toBe(7000);
    await press("Use my values");
    await press("Save");
    await waitFor(() => expect(said()).toMatch(/^The changes were saved/));
    expect(one("conh-2").timeout_ms).toBe(2000);
    expect(sentTo(sent, "PUT", /conh-2$/)).toHaveLength(2);

    await change();
    await press("Use their values");
    await press("Save");
    await waitFor(() => expect(sentTo(sent, "PUT", /conh-2$/)).toHaveLength(4));
    expect(one("conh-2").timeout_ms).toBe(7000);
  });

  it("deletes one, and puts it back", async () => {
    const sent = open("/api/shop/handlers");
    await rowOf("Tell the team about refunds");
    await chooseIn("More actions for Tell the team about refunds", "Delete…");
    await press("Delete");
    await waitFor(() => expect(said()).toBe("The watch was deleted"));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /conh-tell\/handlers$/)[0]?.body).toMatchObject({ kind: "watch", args: { channel: "store-refunds" } }));
  });

  it("adds a policy, which says in one sentence what it will do", async () => {
    const sent = open("/api/courier/handlers", http.get("/api/v1/portal/connections/courier/handlers", () => HttpResponse.json({ connection: "courier", data: [] })));
    expect(await screen.findByText("No handlers yet")).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole("button", { name: "Add handler…" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /^policy/i }));
    await press("Add policy");
    expect(await screen.findByText("Choose an automation.")).toBeInTheDocument();
    await choose(/^Automation/, /^Check refunds/);
    fireEvent.click(screen.getByRole("radio", { name: /^Everyone/ }));
    await type(/^Limit in dollars/, "250");
    await press("Add policy");
    await waitFor(() => expect(said()).toBe("The policy was added. It applies from the next call."));
    expect(sentTo(sent, "POST", /conh-refunds\/handlers$/)[0]?.body).toMatchObject({ kind: "policy", connection: "courier", everyone: true, args: { limit: 250 }, on_failure: "hold", timeout_ms: 2000 });
  });

  it("can be tried again when they did not load, and says that they still work", async () => {
    open("/api/shop/handlers", http.get("/api/v1/portal/connections/shop/handlers", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText(/The handlers still work/)).toBeInTheDocument();
  });
});

describe("what a handler is sent as", () => {
  it("keeps what is stored", () => {
    const h = one("conh-3");
    const d = draftOf("transform", h);
    expect(d.people).toEqual(["persona:analyst", "david.park@example.com"]);
    expect(sentOf("transform", h.connection, d, [{ name: "digits", type: "int", required: true }])).toMatchObject({ personas: ["analyst"], users: ["david.park@example.com"], everyone: false, args: { digits: 4 }, protected: ["body.customer.mail"], operations: h.operations });
  });

  it("approves only what the form offers", () => {
    const d = { ...draftOf("policy"), approve: true };
    expect(approvalOf(d, 5)).toMatchObject({ approve: true, version: 5 });
    expect(approvalOf(d, null)).toEqual({ approve: false });
    expect(approvalOf({ ...d, approve: false }, 5)).toEqual({ approve: false });
  });

  it("leaves out what was not chosen", () => {
    const d = { ...draftOf("policy"), only: "all" as const, operations: ["x"], who: "all" as const, people: ["a@example.com"] };
    expect(choiceOf(d)).toEqual({ operations: [], personas: [], users: [], conditions: [] });
    expect(missingIn(draftOf("policy"))).toEqual(["the automation", "the people"]);
    expect(missingIn({ ...d, automation: "a", only: "some", operations: [] })).toEqual(["the operations"]);
  });

  it("reads a condition, a list and a value by its type", () => {
    expect(conditionOf({ id: "1", cells: { field: "body.customer.id", equals: "7" } })).toEqual({ in: "body", name: "customer.id", equals: "7" });
    expect(conditionOf({ id: "1", cells: { in: "query", name: "state", equals: "sent" } })).toEqual({ in: "query", name: "state", equals: "sent" });
    expect(conditionOf({ id: "1", cells: { field: "header.x", equals: "7" } })).toBeNull();
    expect([readList("a, b,"), readList("[1,2]"), readList("[1,")]).toEqual([["a", "b"], [1, 2], null]);
    const p = (name: string, type: string) => ({ name, type, required: false });
    expect(argsOf({ a: "3", b: "true", c: "x,y", d: "", e: "z" }, [p("a", "int"), p("b", "bool"), p("c", "list"), p("d", "int")])).toEqual({ a: 3, b: true, c: ["x", "y"], e: "z" });
  });
});

describe("a handler in words", () => {
  it("says what happens while it cannot run, and what happened when it failed", () => {
    expect(sayCannot({ kind: "policy", on_failure: "deny" })).toBe("These calls are rejected");
    expect(sayCannot({ kind: "policy", on_failure: "hold" })).toBe("These calls wait for an administrator");
    expect(sayCannot({ kind: "transform", on_failure: "original" })).toBe("The original responses are returned");
    expect(sayFailed({ kind: "transform", on_failure: "fail" })).toBe("These calls failed.");
    expect(sayFailed({ kind: "watch", on_failure: "" })).toBe("");
  });

  it("names a few and counts the rest", () => {
    expect(someOf(["a", "b", "c"])).toBe("a, b and c");
    expect(someOf(["a", "b", "c", "d"])).toBe("a, b and 2 others");
    expect(sayWho({ personas: ["support"], users: ["a@example.com"] }, () => "Ann")).toBe("Persona “support” and Ann");
    expect(sayWho({ personas: [], users: [] }, String)).toBe("Everyone");
    expect(sayConditions([{ in: "body", name: "currency", equals: "USD" }])).toBe(", only when currency is USD");
    expect(sayProtected(["hive.hr.employees.phone"])).toBe("Protects phone");
    expect(sayLast(one("conh-1"))).toBe("12 calls, 3 waited, 1 rejected, 2 failures");
    expect(sayLast({ kind: "watch", stats: undefined } as never)).toBe("No runs");
  });
});
