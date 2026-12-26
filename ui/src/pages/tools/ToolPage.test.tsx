import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockToolPage } from "@/mocks/data/toolStore";
import { problem, stale } from "@/mocks/handlers/answers";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openTools, press, where } from "./testTools";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.removeItem("mock-persona");
  vi.unstubAllGlobals();
});

const toast = () => useToastState.getState().shown;
const open = (rest: string, ...first: Parameters<typeof openTools>[1][]) => openTools(`/admin/tools/${rest}`, ...(first as []));
const card = async (name: string) => within((await screen.findByRole("heading", { name: new RegExp(`^${name}`) })).closest<HTMLElement>("[data-slot=card]")!);
const pageOf = (name: string, more: object) => answers("/tools/:name/page", { ...mockToolPage(name, false)!, ...more } as never);

it("says that a tool was not found, with the way to the others", async () => {
  open("nothing_here");
  expect(await screen.findByText("This tool was not found")).toBeInTheDocument();
  await press("button", "Go to Tools");
  expect(where()).toBe("/admin/tools");
});

it("says that the tool could not be loaded, and tries again", async () => {
  open("trino_query", http.get(`${ADMIN}/tools/:name/page`, () => problem(500, "no"), { once: true }));
  await press("button", "Try again");
  expect(await screen.findByRole("heading", { name: "Run a query", level: 1 })).toBeInTheDocument();
});

it("tells what assistants are told, its arguments and who may use it", async () => {
  open("trino_query");
  expect(await (await card("What assistants are told")).findByText(/Runs one read-only SQL query/)).toBeInTheDocument();
  const args = await card("Arguments");
  expect(args.getByText("timeout_seconds")).toBeInTheDocument();
  expect((await card("Who may use it")).getByRole("link", { name: "Administrator" })).toHaveAttribute("href", "/admin/personas/admin");
});

it("writes a description, and takes it back", async () => {
  const sent = open("crm_get_account");
  await press("button", "Write a description");
  const field = screen.getByLabelText(/^Description/);
  fireEvent.change(field, { target: { value: "Reads one account." } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(toast()?.text).toMatch(/^The description is saved/));
  expect(sent.find((r) => r.method === "PUT")).toMatchObject({ path: expect.stringContaining("tool.crm_get_account.description"), body: { value: "Reads one account." } });
  expect(await screen.findByText("Reads one account.")).toBeInTheDocument();
  toast()!.undo!();
  expect(await screen.findByText(/^This tool has no description/)).toBeInTheDocument();
});

it("keeps the text when it was not saved, and asks before it is given up", async () => {
  open("trino_browse", http.put(`${ADMIN}/config/entries/:key`, () => problem(500, "The database did not answer")));
  await press("button", "Edit");
  const field = screen.getByLabelText(/^Description/);
  fireEvent.change(field, { target: { value: "Mine" } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText(/Your text is still here/)).toBeInTheDocument();
  expect(field).toHaveValue("Mine");
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  const question = await screen.findByRole("dialog", { name: "Discard your changes?" });
  fireEvent.click(within(question).getByRole("button", { name: "Discard" }));
  expect(await screen.findByRole("button", { name: "Edit" })).toBeInTheDocument();
});

it("shows the text somebody else saved meanwhile before it replaces it", async () => {
  open("trino_browse", http.put(`${ADMIN}/config/entries/:key`, ({ request }) => stale(request, "newer", "marcus.johnson@example.com"), { once: true }));
  await press("button", "Edit");
  fireEvent.change(screen.getByLabelText(/^Description/), { target: { value: "Mine" } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText(/changed this text while you were writing/)).toBeInTheDocument();
  await press("button", "Show their text");
  expect(screen.getByLabelText("Their text")).toHaveTextContent(mockToolPage("trino_browse", false)!.description);
  await press("button", "Save my text");
  await waitFor(() => expect(toast()?.text).toMatch(/^The description is saved/));
});

it("goes back to the original text after asking", async () => {
  const sent = open("trino_query");
  await press("button", "See what was changed");
  await press("button", "Use the original…");
  const question = await screen.findByRole("dialog", { name: "Use the original description again?" });
  fireEvent.click(within(question).getByRole("button", { name: "Use the original" }));
  await waitFor(() => expect(sent.some((r) => r.method === "DELETE")).toBe(true));
  expect(await screen.findByText("This is the original text.")).toBeInTheDocument();
});

it("does not offer what only the configuration file can change", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open("trino_query");
  expect(await screen.findByRole("heading", { name: "Run a query", level: 1 })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
});

it("says why a tool is hidden: by its name, by a rule, or by the file", async () => {
  open("crm__delete_note");
  expect(await screen.findByText("Assistants are not told that this tool exists.")).toBeInTheDocument();
  await press("link", /in Visibility$/);
  expect(where()).toBe("/admin/tools/crm__delete_note/visibility");
});

it("hides a tool and shows it again", async () => {
  open("trino_export/visibility");
  await press("button", "Hide from assistants…");
  await press("button", "Hide it");
  expect(await screen.findByText("It was hidden by its name. Only this tool is affected.")).toBeInTheDocument();
  await press("button", "Show to assistants");
  expect(await screen.findByText("Shown")).toBeInTheDocument();
});

it("leads to the rule that hides a tool, with the others it hides", async () => {
  open("crm__delete_note/visibility", pageOf("crm__delete_note", { hidden: { why: "rule", rule: "crm__delete_*" }, also_hidden: [{ name: "crm__delete_account", title: "Delete an account" }] }));
  expect(await screen.findByRole("link", { name: "Delete an account" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Show to assistants" })).toBeNull();
  await press("link", "Open the rules that hide tools");
  expect(await screen.findByRole("dialog", { name: "Rules that hide tools" })).toBeInTheDocument();
});

it("says that the list in the file leaves the tool out, and that showing failed", async () => {
  open("trino_export/visibility", pageOf("trino_export", { hidden: { why: "file" }, read_only: true }));
  expect(await screen.findByText(/lists the tools that are shown, and this one is not on the list/)).toBeInTheDocument();
  cleanup();
  open("trino_export/visibility", pageOf("trino_export", { hidden: { why: "name" } }), http.post(`${ADMIN}/tools/bulk`, () => problem(500, "no")));
  await press("button", "Show to assistants");
  expect(await screen.findByText("It was not shown.")).toBeInTheDocument();
});

const access = (persona: string, more: object) => ({ persona, name: persona, may: false, forbidden: false, no_connection: false, people: 2, ...more });

it("says for each persona which rule decides", async () => {
  open("trino_export/visibility", pageOf("trino_export", { access: [access("All", { may: true, rule: "*" }), access("One", { may: true, rule: "trino_*" }), access("No", { rule: "trino_ex*", forbidden: true }), access("None", { people: 0 }), access("Far", { rule: "trino_*", no_connection: true })] }));
  const list = await card("Who may use it");
  for (const says of [/allows all tools/, /trino_\* allows it/, /forbids it/, /No rule allows it/, /may not use its connection/]) {
    expect(list.getByRole("row", { name: says })).toBeInTheDocument();
  }
  expect(list.getByText("Nobody")).toBeInTheDocument();
  fireEvent.click(list.getByRole("radio", { name: "May use it 2" }));
  expect(list.queryByText("No rule allows it")).toBeNull();
});

it("finds a persona among many", async () => {
  open("trino_export/visibility", pageOf("trino_export", { access: Array.from({ length: 30 }, (_, i) => access(`Team ${i + 1}`, {})) }));
  const list = await card("Who may use it");
  expect(list.getByRole("button", { name: "Show all 30" })).toBeInTheDocument();
  fireEvent.change(list.getByLabelText("Search personas"), { target: { value: "Team 30" } });
  expect(list.getAllByRole("row")).toHaveLength(2);
  fireEvent.change(list.getByLabelText("Search personas"), { target: { value: "nobody" } });
  expect(list.getByText("No persona matches.")).toBeInTheDocument();
});

it("shows how a tool is used, and opens one of its calls", async () => {
  open("trino_describe_table/activity");
  expect(await screen.findByRole("heading", { name: "Why calls failed" })).toBeInTheDocument();
  fireEvent.click(await screen.findByRole("radio", { name: /\d+ failed/ }));
  expect(await screen.findByRole("button", { name: "All failed calls of this tool" })).toBeInTheDocument();
  fireEvent.click(within(await screen.findByRole("list", { name: /^\d+ calls?$/ })).getAllByRole("link")[0]!);
  expect(where()).toMatch(/^\/admin\/tools\/trino_describe_table\/activity\?open=/);
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
});

it("says that calls are not recorded", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open("trino_query/activity");
  expect(await screen.findByText(/it is not known how often this tool is used/)).toBeInTheDocument();
});

const RULES_AT = `${ADMIN}/gateway/connections/:name/enrichment-rules`;

it("shows the rules that add data to the answers, and turns one off", async () => {
  const sent = open("calendar__get_event/enrichment");
  const list = await card("Data added to the answers");
  expect(await list.findByText(/All 2 rules are on/)).toBeInTheDocument();
  expect(list.getByRole("link", { name: "Store of the event" })).toHaveAttribute("href", "/admin/connections/mcp/calendar/enrichment?rule=en-1");
  fireEvent.click(list.getByRole("switch", { name: /Store of the event/ }));
  expect(await list.findByText(/1 of 2 rules are on/)).toBeInTheDocument();
  expect(sent.find((r) => r.method === "PUT")?.body).toMatchObject({ enabled: false });
});

it("says that a rule could not be turned off", async () => {
  open("calendar__get_event/enrichment", http.put(`${RULES_AT}/:id`, () => problem(500, "The database did not answer")));
  fireEvent.click((await screen.findAllByRole("switch"))[0]!);
  expect(await screen.findByRole("alert")).toHaveTextContent("It could not be turned");
});

it("offers the first rule where there is none", async () => {
  open("crm_get_account/enrichment");
  await press("button", "Add a rule");
  expect(where()).toBe("/admin/connections/mcp/acme-crm-gateway/enrichment?rule=new");
});

it("says that the rules could not be loaded, or that there can be none", async () => {
  open("calendar__get_event/enrichment", http.get(RULES_AT, () => problem(500, "no")));
  expect(await screen.findByText(/^The rules could not be loaded/)).toBeInTheDocument();
  cleanup();
  localStorage.setItem("mock-persona", "no-database");
  open("calendar__get_event/enrichment");
  expect(await screen.findByText("There are no rules on this server")).toBeInTheDocument();
});
