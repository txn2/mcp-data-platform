import { configure, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { UseLine } from "@/api/admin/hooks/users";
import { hushToast, useToastState } from "@/lib/toast";
import { mockPersonOf, mockResetPeople } from "@/mocks/data/accessPeople";
import { accessUserHandlers } from "@/mocks/handlers/accessUsers";
import { personaHandlers } from "@/mocks/handlers/personas";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { readUsers } from "./AddUsers";
import { UserRoutes } from "./UserRoutes";
import { whyOf } from "./UseTab";

// A page is loaded when it is opened, which takes longer while other tests run.
configure({ asyncUtilTimeout: 4000 });

const PEOPLE = "/api/v1/admin/people";
const DAVID = "/david.park@example.com";

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  mockResetPeople();
  Object.defineProperty(navigator, "clipboard", { value: { writeText: vi.fn(async () => undefined) }, configurable: true });
});
afterEach(() => { cleanup(); hushToast(); });

function open(path = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...accessUserHandlers, ...personaHandlers, ...sharedHandlers);
  renderAt(`/admin/users${path}`, (at) => <UserRoutes route={at.currentPath.replace(/^\/portal|\?.*$/g, "")} {...at} />);
  return sent;
}

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const toast = () => useToastState.getState().shown;
const bodies = (sent: { method: string; path: string; body?: unknown }[], path: string) => sent.filter((s) => s.method === "POST" && s.path === `${PEOPLE}${path}`).map((s) => s.body);
async function menu(of: string, item: string) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}
async function pick(field: RegExp, text: string, option: RegExp) {
  const box = await screen.findByRole("combobox", { name: field });
  fireEvent.click(box);
  fireEvent.change(box, { target: { value: text } });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

it("lists who has access and why, newest sign-in first, and finds those without a persona", async () => {
  open();
  const david = await screen.findByRole("row", { name: /David Park/ });
  expect(david).toHaveTextContent("Finance Executive, Inventory Analyst");
  expect(david).toHaveTextContent("Role finance_executive and in the portal");
  expect(screen.getAllByRole("row")[1]).toHaveTextContent("Sarah Chen");
  await press("Show users");
  expect(await screen.findByRole("row", { name: /Kevin Wilson/ })).toHaveTextContent("The role contractor assigns none");
  await waitFor(() => expect(screen.queryByRole("row", { name: /David Park/ })).toBeNull());
});

it("reads names and addresses as they are pasted, and keeps what is no address", () => {
  expect(readUsers("Dana Lund <Dana@example.com>, ola@example.com\nola@example.com; nobody")).toEqual({
    users: [{ email: "dana@example.com", first_name: "Dana", last_name: "Lund" }, { email: "ola@example.com", first_name: "", last_name: "" }],
    wrong: ["nobody"],
  });
});

it("adds several people at once, leaves those who are here alone, and takes it back", async () => {
  const sent = open();
  await press("Add users");
  fireEvent.click(screen.getByRole("radio", { name: "Several users" }));
  fireEvent.change(screen.getByLabelText(/^Email addresses/), { target: { value: "Dana Lund <dana@example.com>, ola@example.com, lisa.chang@example.com" } });
  expect(await screen.findByText(/One is already a user and is not changed: Lisa Chang/)).toBeInTheDocument();
  await press("Add 2 users");
  await waitFor(() => expect(toast()?.text).toContain("2 users are added"));
  expect(bodies(sent, "/new")).toEqual([{ users: [{ email: "dana@example.com", first_name: "Dana", last_name: "Lund" }, { email: "ola@example.com", first_name: "", last_name: "" }], personas: [] }]);
  expect(await screen.findByRole("row", { name: /Dana Lund/ })).toBeInTheDocument();
  toast()?.undo?.();
  await waitFor(() => expect(screen.queryByRole("row", { name: /Dana Lund/ })).toBeNull());
});

it("says who stays when adding is undone after somebody was changed", async () => {
  open("", http.post("/api/v1/portal/undo/:id", () => HttpResponse.json({ status: "ok", not_restored: 1 })));
  await press("Add users");
  fireEvent.change(screen.getByLabelText(/^Email address/), { target: { value: "dana@example.com" } });
  await press("Add");
  await waitFor(() => expect(toast()?.undo).toBeDefined());
  toast()!.undo!();
  await waitFor(() => expect(toast()?.text).toBe("Undone, but 1 user stays: changed since"));
});

it("adds nobody who is here already, and keeps what was typed when the server refuses", async () => {
  open("", http.post(`${PEOPLE}/new`, () => HttpResponse.json({ detail: "the database is full" }, { status: 500 })));
  await press("Add users");
  const address = screen.getByLabelText(/^Email address/);
  fireEvent.change(address, { target: { value: "lisa.chang@example.com" } });
  expect(await screen.findByText("Lisa Chang already uses this address.")).toBeInTheDocument();
  fireEvent.change(address, { target: { value: "dana@example.com" } });
  await waitFor(() => expect(screen.queryByText("Lisa Chang already uses this address.")).toBeNull());
  await press("Add");
  expect(await screen.findByText(/No users were added: the database is full/)).toBeInTheDocument();
  expect(address).toHaveValue("dana@example.com");
});

it("stops several users at once, says who, and gives it back", async () => {
  const sent = open("?q=park");
  await screen.findByRole("row", { name: /David Park/ });
  fireEvent.click(screen.getByRole("checkbox", { name: "Select David Park" }));
  await menu("More", "Block access…");
  const ask = await screen.findByRole("dialog", { name: "Block access for “David Park”?" });
  expect(ask).toHaveTextContent("keys, endpoints, and automations they own or wrote");
  await waitFor(() => expect(within(ask).getByRole("button", { name: "Block access" })).toBeEnabled());
  fireEvent.click(within(ask).getByRole("button", { name: "Block access" }));
  await waitFor(() => expect(toast()?.text).toBe("David Park has no access now"));
  expect(bodies(sent, "/access")).toEqual([{ people: ["david.park@example.com"], no_access: true }]);
  expect(await screen.findByRole("row", { name: /David Park/ })).toHaveTextContent("No access");
});

it("does not stop the last administrator", async () => {
  open("", http.post(`${PEOPLE}/access/check`, () => HttpResponse.json({ refused: "Nobody else would be an administrator.", changes: 1, external: 0, no_access: 1, not_confirmed: 0, not_signed_in: 0, makes_administrators: 0 })));
  await menu("Actions for Sarah Chen", "Block access…");
  const ask = await screen.findByRole("dialog", { name: "At least one administrator is required" });
  expect(within(ask).queryByRole("button", { name: "Block access" })).toBeNull();
});

it("says what gives each persona and role, and what is lost with one", async () => {
  const sent = open(DAVID);
  expect(await screen.findByText("Assigned by the role finance_executive")).toBeInTheDocument();
  expect((await screen.findAllByText(/Added by Lisa Chang/)).length).toBeGreaterThan(0);
  expect(screen.getByText("Assigns no persona. Access to run 2 automations")).toBeInTheDocument();
  await press("Remove the persona Inventory Analyst");
  const ask = await screen.findByRole("dialog", { name: "Remove the persona “Inventory Analyst”?" });
  expect(await within(ask).findByText(/They can no longer use \d+ tools? and \d+ connections?/)).toBeInTheDocument();
  fireEvent.click(within(ask).getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(toast()?.text).toBe("Inventory Analyst was removed from David Park"));
  expect(bodies(sent, "/access")).toEqual([{ people: ["david.park@example.com"], remove_personas: ["inventory-analyst"] }]);
  await waitFor(() => expect(screen.queryByRole("button", { name: "Remove the persona Inventory Analyst" })).toBeNull());
});

it("warns before it makes somebody an administrator, and says when someone else was faster", async () => {
  open(DAVID, http.post(`${PEOPLE}/access`, () => HttpResponse.json({ detail: "it was changed", code: "changed-since", by: "lisa.chang@example.com", current: "9" }, { status: 409 })));
  await press("Add personas");
  await pick(/^Personas/, "admin", /Administrator/);
  expect(await screen.findByText("This makes the user an administrator.")).toBeInTheDocument();
  expect(await screen.findByText(/They can use \d+ more tools/)).toBeInTheDocument();
  await press("Add");
  expect(await screen.findByText(/^Nothing was /)).toBeInTheDocument();
  expect(toast()).toBeFalsy();
});

it("says what comes with another address, and refuses one that somebody signs in with", async () => {
  const sent = open(DAVID);
  await press("Add an email address");
  await pick(/^Email address/, "lisa.chang@example.com", /lisa\.chang/);
  expect(await screen.findByText(/Users cannot be merged/)).toBeInTheDocument();
  await press("Add");
  expect(bodies(sent, `${DAVID}/addresses`)).toEqual([]);
  // What was chosen is a button now, which opens the list again.
  fireEvent.click(screen.getByRole("button", { name: /lisa\.chang@example\.com/ }));
  await pick(/^Email address/, "shared@example.com", /shared/);
  expect(await screen.findByText(/3 shared items, 1 saved view and 1 site\. David gets access to all of it/)).toBeInTheDocument();
  await press("Add");
  await waitFor(() => expect(toast()?.text).toContain("The address was added"));
  expect(await screen.findByText("shared@example.com")).toBeInTheDocument();
});

it("removes an address, but never the first one", async () => {
  open(DAVID);
  await menu("More actions for d.park@old-example.com", "Remove…");
  const ask = await screen.findByRole("dialog", { name: "Remove this address?" });
  expect(ask).toHaveTextContent("Messages will go to david.park@example.com instead.");
  fireEvent.click(within(ask).getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(screen.queryByText("d.park@old-example.com")).toBeNull());
  await menu("More actions for david@analytics.example.com", "Set as main address…");
  await press("Set as main address");
  fireEvent.keyDown(await button("More actions for david.park@example.com"), { key: "Enter" });
  expect(await screen.findByRole("menuitem", { name: /Remove…/ })).toHaveAttribute("aria-disabled", "true");
});

it("answers whether a user can use something, and why", async () => {
  open(`${DAVID}/use`);
  const search = await screen.findByRole("textbox", { name: "Search permissions" });
  fireEvent.change(search, { target: { value: "trino_query" } });
  const line = (await screen.findAllByRole("listitem")).find((l) => /trino_query/.test(l.textContent ?? ""))!;
  expect(line).toHaveTextContent(/Yes|No/);
  expect(line).toHaveTextContent(/“(Finance Executive|Inventory Analyst)”/);
  fireEvent.change(search, { target: { value: "nothing like this" } });
  expect(await screen.findByText("No results")).toBeInTheDocument();
  await press("Show all");
  expect(search).toHaveValue("");
});

it("explains a tool that no single persona allows together with its connection", () => {
  const p = (display_name: string, rule = "", why: "denies" | "no_rule" = "no_rule") => ({ name: display_name.toLowerCase(), display_name, rule, why });
  const line = { name: "trino_query", title: "Query", can: false, by: [], not: [] } as unknown as UseLine;
  expect(whyOf({ ...line, tool_by: [p("Finance", "trino_*")], connection: "warehouse", connection_by: p("Store") })).toBe("“Finance” allows the tool with the rule trino_*, and “Store” the connection warehouse. One persona must allow both");
  expect(whyOf({ ...line, not: [p("Finance", "*_delete_*", "denies"), p("Store", "", "no_rule")] })).toBe("“Finance” denies it with the rule *_delete_*. “Store” has no rule that allows it");
  expect(whyOf(line, "No permissions while access is blocked.")).toBe("No permissions while access is blocked.");
});

it("says why somebody without access can use nothing, and gives it back", async () => {
  open("/emily.watson@example.com");
  expect(await screen.findByText("Emily has no access.")).toBeInTheDocument();
  expect(screen.getByText("No permissions while access is blocked.")).toBeInTheDocument();
  await press("Restore access…");
  const ask = await screen.findByRole("dialog", { name: "Restore access for “Emily Watson”?" });
  await waitFor(() => expect(within(ask).getByRole("button", { name: "Restore access" })).toBeEnabled());
  fireEvent.click(within(ask).getByRole("button", { name: "Restore access" }));
  await waitFor(() => expect(screen.queryByText("Emily has no access.")).toBeNull());
});

it("says that a user is not there, and that one could not be loaded", async () => {
  open("/nobody@example.com");
  expect(await screen.findByText("This user was not found")).toBeInTheDocument();
  cleanup();
  open(DAVID, http.get(`${PEOPLE}/:email/page`, () => HttpResponse.json({ detail: "down" }, { status: 500 })));
  expect(await screen.findByText("This user could not be loaded", undefined, { timeout: 8000 })).toBeInTheDocument();
});

it("says for No access what counts again, and that nothing counts now", async () => {
  open("/emily.watson@example.com");
  const list = await screen.findByRole("list", { name: "Personas" });
  expect(within(list).getByText("Data Engineer").closest("li")).toHaveTextContent("Not in effect");
  expect(within(list).getByText("Store Manager").closest("li")).toHaveTextContent("Added by");
  expect(screen.queryByRole("list", { name: "Personas not in effect" })).toBeNull();
  expect(screen.getByText("No permissions while access is blocked.")).toBeInTheDocument();
});

it("says that a persona that was added by hand is not there any more", async () => {
  mockPersonOf("kevin.wilson@example.com")!.hand = [{ persona: "holiday-help", assigned_by: "lisa.chang@example.com", assigned_at: new Date().toISOString() }];
  open("/kevin.wilson@example.com");
  const list = await screen.findByRole("list", { name: "Personas not in effect" });
  expect(list).toHaveTextContent("This persona was deleted");
  expect(screen.getByText(/The role contractor assigns no persona/)).toBeInTheDocument();
  expect(screen.queryByText("The sign-in system has not confirmed this email address.")).toBeNull();
});

it("says under the name what is wrong and why, and nothing when they can work", async () => {
  open("/kevin.wilson@example.com");
  expect(await screen.findByText(/the role contractor assigns none/)).toBeInTheDocument();
  expect(screen.getAllByRole("status").some((el) => el.textContent?.startsWith("No persona"))).toBe(true);
  cleanup();
  open("/david.park@example.com");
  expect((await screen.findAllByText(/^Last sign-in \d+ min ago$/)).length).toBeGreaterThan(0);
  expect(screen.queryByText("Persona assigned")).toBeNull();
});
