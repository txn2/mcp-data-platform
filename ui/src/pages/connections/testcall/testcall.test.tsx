import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import type { TestOutcome, TestStep } from "@/api/admin/hooks/connectionHandlers";
import { choose, press, sentTo, type } from "@/test/doing";
import { open, startWithMocks } from "../testConnections";
import { differencesOf } from "./differences";
import { argumentsOf, callProblem, emptyDraft, fromArguments, isLine, testOf } from "./draft";
import { headOf } from "./outcome";

startWithMocks();

const TEST = "/api/v1/portal/connections/shop/handlers/test";
const result = async () => (await screen.findByRole("heading", { name: "Result" })).closest("[data-slot=card]") as HTMLElement;

describe("trying a call", () => {
  it("starts from a call that was made, and says who decided", async () => {
    const sent = open("/api/shop/test");
    await choose(/^Copy from a recent call/, /^accept_return/);
    expect(await screen.findByText(/^Filled in from accept_return by/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: /^Caller/ })).toBeInTheDocument());
    await press("Test");
    expect(await screen.findByText("The call would wait for approval")).toBeInTheDocument();
    expect(screen.getByText("This refund is over $500. Handler: “Check refunds”.")).toBeInTheDocument();
    expect(screen.getByText(/An administrator can approve it\. The call is not sent before that\./)).toBeInTheDocument();
    expect(sentTo(sent, "POST", /handlers\/test$/)[0]?.body).toMatchObject({ as_user: "lisa.chang@example.com", arguments: { operation_id: "accept_return", path_params: { return_id: "4711" } } });
  });

  it("says so when what was sent was not kept", async () => {
    open("/api/shop/test");
    await choose(/^Copy from a recent call/, /^delete_customer/);
    expect(await screen.findByText(/The request data was not stored, so enter the values yourself/)).toBeInTheDocument();
  });

  it("takes a typed path, shows what the person gets, and says when the call was changed since", async () => {
    open("/api/shop/test");
    await choose(/^Copy from a recent call/, /^get_order/);
    await screen.findByText(/^Filled in from get_order/);
    await type(/^Example response/, '{"status":200,"body":{"customer":{"phone":"+1 555 010 4471"}}}');
    await press("Test");
    expect(await screen.findByText("The call would be sent")).toBeInTheDocument();
    const card = await result();
    expect(within(card).getByText("body.customer.phone")).toBeInTheDocument();
    await type(/^Example response/, "");
    expect(await within(card).findByText("The call was changed after this test. Run the test again.")).toBeInTheDocument();
  });

  it("needs a person and an operation, and says which", async () => {
    const sent = open("/api/shop/test");
    await press("Test");
    expect(await screen.findByText("Select a person or a persona.")).toBeInTheDocument();
    expect(sentTo(sent, "POST", /handlers\/test$/)).toEqual([]);
  });

  it("stays as it is when the test did not work", async () => {
    open("/api/shop/test", http.post(TEST, () => HttpResponse.json({ detail: "no persona is named “gone”" }, { status: 400 })));
    await choose(/^Copy from a recent call/, /^get_order/);
    await screen.findByText(/^Filled in from/);
    await press("Test");
    expect(await screen.findByText(/no persona is named “gone”/)).toBeInTheDocument();
  });

  it("keeps the call when it is written as JSON, and says why it cannot go back", async () => {
    open("/api/shop/test");
    await choose(/^Copy from a recent call/, /^accept_return/);
    await screen.findByText(/^Filled in from/);
    fireEvent.click(screen.getByRole("radio", { name: "JSON" }));
    const json = await screen.findByRole("textbox", { name: /^Call \(JSON\)/ });
    expect((json as HTMLTextAreaElement).value).toMatch(/"return_id": "4711"/);
    fireEvent.change(json, { target: { value: '{"operation_id":"accept_return","timeout":5}' } });
    fireEvent.click(screen.getByRole("radio", { name: "Form" }));
    expect(await screen.findByText("The form does not support “timeout”. Continue in JSON, or remove it.")).toBeInTheDocument();
  });
});

describe("the call as the tool gets it", () => {
  it("writes each kind its own way", () => {
    expect(argumentsOf("trino", { ...emptyDraft("trino"), sql: "SELECT 1" })).toEqual({ sql: "SELECT 1" });
    expect(argumentsOf("graphql", { ...emptyDraft("graphql"), query: "{ a }", variables: '{"id":1}' })).toEqual({ query: "{ a }", variables: { id: 1 } });
    expect(argumentsOf("api", { ...emptyDraft("api"), line: "post /orders", body: '{"a":1}' })).toEqual({ method: "POST", path: "/orders", body: { a: 1 } });
    expect(argumentsOf("mcp", { ...emptyDraft("mcp"), json: '{"day":1}' })).toEqual({ day: 1 });
  });

  it("asks as a person or as a persona", () => {
    expect(testOf("trino", { ...emptyDraft("trino"), who: "persona:support", sql: "x" })).toEqual({ tool: "trino_query", arguments: { sql: "x" }, as_persona: "support" });
    expect(testOf("trino", { ...emptyDraft("trino"), who: "a@example.com", sql: "x", answer: "[1]" })).toMatchObject({ as_user: "a@example.com", result: [1] });
  });

  it("reads a call back into the fields, or says what has none", () => {
    expect(fromArguments("api", { method: "GET", path: "/a" })).toMatchObject({ line: "GET /a", op: null });
    expect(fromArguments("api", { method: "GET", path: "/a", query_params: { b: 1 } })).toMatch(/Continue in JSON/);
    expect(isLine("GET /orders/1")).toBe(true);
    expect(isLine("orders")).toBe(false);
  });

  it("says what is wrong with a call that is written as JSON", () => {
    expect(callProblem("trino", '{"sql":""}')).toBe("“sql” is required and must be text.");
    expect(callProblem("api", '{"method":"FETCH","path":"/a"}')).toMatch(/must be GET/);
    expect(callProblem("api", '{"method":"GET","path":"a"}')).toMatch(/must start with \//);
    expect(callProblem("api", "[1]")).toMatch(/as one object/);
    expect(callProblem("mcp", '{"a":')).toMatch(/^This is not valid JSON\. Line 1/);
  });
});

describe("what came of it, in words", () => {
  const step = (outcome: TestStep["outcome"], more: Partial<TestStep> = {}): TestStep => ({ id: outcome, kind: "policy", script: "check", ms: 1, outcome, ...more });
  const head = (o: Partial<TestOutcome>) => headOf({ outcome: "runs", operation: "x", persona: "analyst", ...o } as TestOutcome, () => "Test", (email) => email);

  it("one refusal is enough", () => {
    const { title, lines } = head({ outcome: "denied", handlers: [step("deny", { says: "Not at night." }), step("require_approval")] });
    expect(title).toBe("The call would be rejected");
    expect(lines).toEqual(["Not at night. Handler: “Test”.", "Another policy requires approval, but one rejection is enough to block the call."]);
  });

  it("names a policy that failed, and a protected column", () => {
    expect(head({ outcome: "held", handlers: [step("error", { error: "line 3" })], approvers: ["a@example.com", "administrators"] }).lines.slice(0, 2)).toEqual(["“Test” failed. According to its settings, the call waits.", "a@example.com or an administrator can approve it. The call is not sent before that."]);
    expect(head({ outcome: "denied", protected_column: true, reason: "phone is used in WHERE." }).lines).toEqual(["The query uses a protected column for something other than displaying it. phone is used in WHERE."]);
  });

  it("says when nothing works on the call, and when a transform breaks it", () => {
    expect(head({}).title).toBe("No handler applies to this call");
    expect(head({ transform_error: "no", transforms: 1 }).title).toBe("The call would be sent, but the response would fail");
    expect(head({ watches: 1, watched_by: [{ id: "w", script: "tell" }] }).lines).toEqual(["No policy applies.", "1 watch would start a run after the call: Test."]);
  });

  it("lists every value that changed", () => {
    expect(differencesOf({ rows: [{ phone: "1", a: 1 }] }, { rows: [{ phone: "2", b: 3 }] })).toEqual([
      { where: "phone in row 1", says: "changed from 1 to 2" }, { where: "a in row 1", says: "was removed" }, { where: "b in row 1", says: "was added: 3" },
    ]);
    expect(differencesOf(1, 2)).toEqual([{ where: "Response", says: "changed from 1 to 2" }]);
  });
});
