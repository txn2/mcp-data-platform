import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import * as download from "@/lib/download";
import { hushToast, useToastState } from "@/lib/toast";
import { mockEvents } from "@/mocks/data/events";
import { mockToolPage } from "@/mocks/data/toolStore";
import { problem } from "@/mocks/handlers/answers";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openTools, press, where } from "../testTools";
import { forgetTyped } from "./useTrying";

const save = vi.spyOn(download, "saveBlob").mockImplementation(() => undefined);

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  // jsdom has neither.
  Element.prototype.scrollIntoView = vi.fn();
  URL.createObjectURL = () => "blob:answer";
  URL.revokeObjectURL = () => undefined;
});
afterEach(() => {
  cleanup();
  hushToast();
  forgetTyped();
  save.mockClear();
  vi.unstubAllGlobals();
});

const toast = () => useToastState.getState().shown;
const answer = async () => within(await screen.findByRole("region", { name: "Answer" }));
const type = async (label: RegExp, value: string) => fireEvent.change(await screen.findByLabelText(label), { target: { value } });
const openTry = (name: string, ...first: HttpHandler[]) => openTools(`/admin/tools/${name}/try`, ...first);
const replies = (body: object) => http.post(`${ADMIN}/tools/:name/try`, () => HttpResponse.json({ outcome: "worked", took_ms: 12, content: [], added: [], cut: false, ...body }));
const tried = (sent: ReturnType<typeof openTools>) => sent.filter((r) => r.path.endsWith("/try")).map((r) => r.body);

async function query(sql: string) {
  await type(/^SQL/, sql);
  await press("button", "Run");
}

it("runs a query with what was filled in, and shows its rows", async () => {
  const sent = openTry("trino_query");
  await type(/^Limit/, "30");
  await query("SELECT * FROM t LIMIT 30");
  const box = await answer();
  expect(await box.findByText("Worked")).toBeInTheDocument();
  expect(box.getByText(/ · 30 rows$/)).toBeInTheDocument();
  expect(box.getByText(/^The call had your own access\./)).toBeInTheDocument();
  expect(tried(sent)).toEqual([{ arguments: { sql: "SELECT * FROM t LIMIT 30", limit: 30 } }]);
  expect(box.getAllByRole("row")).toHaveLength(26);
  fireEvent.click(box.getByRole("button", { name: "Show 5 more" }));
  expect(box.getAllByRole("row")).toHaveLength(31);
  fireEvent.click(box.getByRole("button", { name: "Download" }));
  expect(save).toHaveBeenCalledWith(expect.objectContaining({ type: "text/csv" }), "trino_query.csv");
  fireEvent.click(box.getByRole("button", { name: "About the table" }));
  expect(box.getByText("Sales by store and day, after returns.")).toBeInTheDocument();
});

it("asks for what is needed before what is optional", async () => {
  openTry("trino_query");
  const [sql, connection] = [await screen.findByLabelText(/^SQL/), screen.getByLabelText(/^Connection/)];
  expect(sql.compareDocumentPosition(connection) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

it("says that there are more rows than the limit let through, and that values changed since", async () => {
  openTry("trino_query");
  await query("SELECT 1");
  expect(await (await answer()).findByText("There are more rows.")).toBeInTheDocument();
  await type(/^SQL/, "SELECT 2");
  expect(screen.getByText("The values on this page are not the ones of this run.")).toBeInTheDocument();
});

it("does not run without what is needed", async () => {
  const sent = openTry("trino_query");
  await press("button", "Run");
  expect(await screen.findByText("Write a query.")).toBeInTheDocument();
  expect(tried(sent)).toEqual([]);
});

it("says why it failed, and what to do", async () => {
  openTry("trino_query");
  await query("SELECT * FROM nowhere");
  const box = await answer();
  expect(await box.findByText(/does not exist/)).toBeInTheDocument();
  expect(box.getByText(/Look for the table in the catalog/)).toBeInTheDocument();
});

it("asks before a tool that can change data runs, with what it is sent", async () => {
  const sent = openTry("shop__cancel_order");
  await type(/^Order/, "10482");
  await press("button", "Run…");
  const question = within(await screen.findByRole("dialog", { name: "Run “Cancel an order”?" }));
  expect(question.getByText(/can change or delete data in shop/)).toHaveTextContent("It runs with your own access.");
  expect(question.getByText("10482")).toBeInTheDocument();
  expect(tried(sent)).toEqual([]);
  fireEvent.click(question.getByRole("button", { name: "Do not run it" }));
  await press("button", "Run…");
  await press("button", "Run it");
  await waitFor(() => expect(tried(sent)).toEqual([{ arguments: { order: "10482" } }]));
});

async function choosePersona(name: string) {
  const box = await screen.findByRole("combobox", { name: /^Run as/ });
  fireEvent.focus(box);
  fireEvent.change(box, { target: { value: name } });
  fireEvent.click(await screen.findByRole("option", { name: new RegExp(name) }));
}

it("runs with the rights of a persona, and says what that means", async () => {
  const sent = openTry("trino_query");
  await choosePersona("Store Manager");
  expect(screen.getByText("This runs with the rights of Store Manager, not yours.")).toBeInTheDocument();
  expect(screen.getByText(/The call is recorded with your name and this persona/)).toBeInTheDocument();
  await query("SELECT 1");
  expect(await (await answer()).findByText(/^The call had the rights of the persona “Store Manager”\./)).toBeInTheDocument();
  expect(tried(sent)).toEqual([expect.objectContaining({ persona: "store-manager" })]);
});

it("says that the persona may not, and leads to the rules", async () => {
  openTry("trino_execute", answers("/tools/:name/page", { ...mockToolPage("trino_execute", false)!, effect: "adds" } as never));
  await choosePersona("Store Manager");
  await type(/^SQL/, "DELETE FROM t");
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByText("Not allowed")).toBeInTheDocument();
  fireEvent.click(box.getByRole("link", { name: "See the rules in Visibility" }));
  expect(where()).toBe("/admin/tools/trino_execute/visibility");
});

it("says once whose rights a refused run had", async () => {
  openTry("platform_info", replies({ outcome: "refused", message: "Not for this persona.", rights: "The call had your own access." }));
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByText(/with your own access$/)).toBeInTheDocument();
  expect(box.queryByText("The call had your own access.")).not.toBeInTheDocument();
});

it("does not offer an automation with the rights of a persona", async () => {
  openTry("run_script");
  expect(await screen.findByText(/^Automations run with the rights of the person who owns them/)).toBeInTheDocument();
  expect(screen.getByRole("combobox", { name: /^Run as/ })).toBeDisabled();
});

it("refuses only the values of a tool that have the rights of an owner", async () => {
  const sent = openTry("manage_script");
  await choosePersona("Store Manager");
  expect(screen.getByText(/^Automations run with the rights/)).toBeInTheDocument();
  expect(screen.getByText("This runs with the rights of Store Manager, not yours.")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("radio", { name: "JSON" }));
  await type(/^Values as JSON/, '{"command": "run"}');
  expect(screen.queryByText("This runs with the rights of Store Manager, not yours.")).not.toBeInTheDocument();
  expect(screen.getByRole("alert")).toHaveTextContent(/^Automations run with the rights/);
  fireEvent.click(screen.getByRole("button", { name: /^Run…?$/ }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(tried(sent)).toEqual([]);
  await type(/^Values as JSON/, '{"command": "list"}');
  expect(screen.getByText("This runs with the rights of Store Manager, not yours.")).toBeInTheDocument();
});

it("says that a person has to approve it, with the request where there is one", async () => {
  openTry("platform_info", replies({ outcome: "held", approval_id: "apr-1" }));
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByText(/A person has to approve this call before it runs/)).toBeInTheDocument();
  fireEvent.click(box.getByRole("button", { name: "See the request in the Inbox" }));
  expect(where()).toBe("/approvals/apr-1");
});

it("shows a picture, a file, a link that is safe and one that is not", async () => {
  openTry("platform_info", replies({ content: [
    { type: "text", text: "Hello" }, { type: "image", data: btoa("x"), mime: "image/png", name: "sales.png" }, { type: "audio", data: btoa("x"), mime: "audio/wav" },
    { type: "file", data: btoa("a"), mime: "text/csv", name: "out/stores.csv", size: 1 },
    { type: "link", uri: "https://docs.example.com/a", name: "Docs" }, { type: "link", uri: "javascript:alert(1)", name: "Bad" },
  ] }));
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByRole("img", { name: "Picture that the tool returned: sales.png" })).toBeInTheDocument();
  expect(box.getAllByRole("link").map((l) => l.textContent)).toEqual(["Docs"]);
  fireEvent.click(box.getAllByRole("button", { name: "Download" }).pop()!);
  expect(save).toHaveBeenCalledWith(expect.anything(), "stores.csv");
});

it("says that nothing came back", async () => {
  openTry("platform_info", replies({}));
  await press("button", "Run");
  expect(await (await answer()).findByText("The tool ran and returned nothing.")).toBeInTheDocument();
});

it("says why the server refused to run it", async () => {
  openTry("platform_info", http.post(`${ADMIN}/tools/:name/try`, () => problem(400, "There is no persona with this name.")));
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByText("Did not run")).toBeInTheDocument();
  expect(box.getByText("There is no persona with this name.")).toBeInTheDocument();
});

it("tries again after the connection dropped, when the tool only reads", async () => {
  const sent = openTry("platform_info", http.post(`${ADMIN}/tools/:name/try`, () => problem(502, ""), { once: true }));
  await press("button", "Run");
  const box = await answer();
  expect(await box.findByText("No answer")).toBeInTheDocument();
  fireEvent.click(box.getByRole("button", { name: "Try again" }));
  expect(await box.findByText("Worked")).toBeInTheDocument();
  expect(tried(sent)).toHaveLength(2);
});

it("stops waiting, and says that the tool may still have run", async () => {
  openTry("crm__add_note", http.post(`${ADMIN}/tools/:name/try`, ({ request }) => new Promise((resolve) => request.signal.addEventListener("abort", () => resolve(problem(499, "aborted"))))));
  await type(/^Account/, "a1");
  await type(/^Text/, "slow");
  await press("button", "Run");
  await press("button", "Stop waiting");
  const box = await answer();
  expect(await box.findByText("You stopped waiting")).toBeInTheDocument();
  expect(box.getByText(/may still have finished what it began/)).toBeInTheDocument();
  expect(box.queryByRole("button", { name: "Try again" })).toBeNull();
});

it("writes the same values as JSON, and names a mistake", async () => {
  const sent = openTry("trino_query");
  await type(/^SQL/, "SELECT 1");
  fireEvent.click(screen.getByRole("radio", { name: "JSON" }));
  const area = await screen.findByLabelText("Values as JSON");
  expect(JSON.parse((area as HTMLTextAreaElement).value)).toEqual({ sql: "SELECT 1" });
  fireEvent.change(area, { target: { value: '{"sql":"SELECT 1","limit":"5"}' } });
  await press("button", "Run");
  expect(await screen.findByText(/“limit” has to be a number/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("radio", { name: "Form" }));
  expect(screen.getByLabelText("Values as JSON")).toBeInTheDocument();
  fireEvent.change(area, { target: { value: '{"sql":"SELECT 1","limit":5}' } });
  fireEvent.click(screen.getByRole("radio", { name: "Form" }));
  expect(await screen.findByLabelText(/^Limit/)).toHaveValue("5");
  await press("button", "Run");
  await waitFor(() => expect(tried(sent)).toEqual([{ arguments: { sql: "SELECT 1", limit: 5 } }]));
});

it("fills in lists, objects and the values that are folded away", async () => {
  const schema = { type: "object", required: ["lines"], properties: {
    lines: { type: "array", items: { type: "object", required: ["item"], properties: { item: { type: "string" } } } },
    to: { type: "object", properties: { city: { type: "string" } } }, gift: { type: "boolean" }, tags: { type: "array", items: { type: "string" } },
    size: { type: "string", enum: ["S", "M"] }, free: {}, day: { type: "string", format: "date" }, note: { type: "string", maxLength: 5 },
  } };
  const sent = openTry("platform_info", answers("/tools/:name/page", { ...mockToolPage("platform_info", false)!, arguments: schema, added: [] } as never));
  await press("button", "7 optional values");
  await type(/^City/, "Oslo");
  fireEvent.click(screen.getByRole("radio", { name: "Yes" }));
  await type(/^Day/, "soon");
  await press("button", "Add another");
  await press("button", "Run");
  expect(await screen.findByRole("button", { name: "Lines, 1, Item" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Lines, 2, Item" })).toBeInTheDocument();
  await press("button", "Remove Lines 2");
  await type(/^Item/, "4711");
  await type(/^Day/, "2026-12-29");
  await press("button", "Run");
  await waitFor(() => expect(tried(sent)).toEqual([{ arguments: { lines: [{ item: "4711" }], to: { city: "Oslo" }, gift: true, day: "2026-12-29" } }]));
});

it("lists the runs, takes up the values of one, and clears the list", async () => {
  openTry("trino_query");
  await query("SELECT 1");
  await screen.findByRole("heading", { name: /^Runs of this visit ?1$/ });
  await query("SELECT * FROM nowhere");
  await screen.findByRole("heading", { name: /^Runs of this visit ?2$/ });
  fireEvent.click(screen.getAllByRole("button", { name: /^Use these values/ })[1]!);
  expect(await screen.findByLabelText(/^SQL/)).toHaveValue("SELECT 1");
  toast()!.undo!();
  await waitFor(() => expect(screen.getByLabelText(/^SQL/)).toHaveValue("SELECT * FROM nowhere"));
  fireEvent.click(screen.getByRole("button", { name: /SELECT 1/ }));
  expect(await (await answer()).findByText("Worked")).toBeInTheDocument();
  await press("button", "Clear the list");
  expect(screen.queryByText(/Runs of this visit/)).toBeNull();
});

it("clears the values, and brings them back", async () => {
  openTry("trino_query");
  await type(/^SQL/, "SELECT 1");
  await press("button", "Clear the values");
  expect(screen.getByLabelText(/^SQL/)).toHaveValue("");
  toast()!.undo!();
  await waitFor(() => expect(screen.getByLabelText(/^SQL/)).toHaveValue("SELECT 1"));
});

it("fills in the values of a recorded call, and runs nothing yet", async () => {
  const event = mockEvents().find((e) => e.tool === "trino_query" && e.event.parameters?.sql)!;
  const sent = openTools(`/admin/tools/trino_query/try?from=${event.id}`);
  expect(await screen.findByText(/^The values come from the call that/)).toBeInTheDocument();
  await waitFor(() => expect(screen.getByLabelText(/^SQL/)).toHaveValue(String(event.event.parameters!.sql)));
  expect(tried(sent)).toEqual([]);
  await press("button", "Hide this");
  expect(where()).toBe("/admin/tools/trino_query/try");
});

it("says that a call was not found, and does not offer to read it again", async () => {
  openTools("/admin/tools/trino_query/try?from=gone");
  expect(await screen.findByText("The recorded call was not found.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
});

it("says that the values of a call were not kept", async () => {
  const event = mockEvents()[0]!;
  openTools("/admin/tools/trino_query/try?from=x", answers("/audit/events/:id/page", { ...event, event: { ...event.event, parameters: undefined }, place: { position: 1, total: 1 } } as never));
  expect(await screen.findByText("The values of this call were not kept.")).toBeInTheDocument();
});

it("says what to do when there is no connection to run it on", async () => {
  openTry("trino_query", answers("/tools/:name/page", { ...mockToolPage("trino_query", false)!, connections: [] } as never));
  await press("button", "Go to Connections");
  expect(where()).toBe("/admin/connections");
});
