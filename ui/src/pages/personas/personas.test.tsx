import { configure, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockAccess } from "@/mocks/data/access";
import { mockResetPeople } from "@/mocks/data/accessPeople";
import { accessUserHandlers } from "@/mocks/handlers/accessUsers";
import { personaHandlers } from "@/mocks/handlers/personas";
import { userHandlers } from "@/mocks/handlers/users";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { toolHandlers } from "@/mocks/handlers/tools";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { PersonaRoutes } from "./PersonaRoutes";

// A page is loaded when it is opened, which takes longer while other tests run.
configure({ asyncUtilTimeout: 4000 });

const PERSONAS = "/api/v1/admin/personas";
const personas = mockAccess.personas;

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  mockResetPeople();
  mockAccess.personas = personas;
  Object.defineProperty(navigator, "clipboard", { value: { writeText: vi.fn(async () => undefined) }, configurable: true });
});
afterEach(() => { cleanup(); hushToast(); });

function open(path = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...personaHandlers, ...accessUserHandlers, ...toolHandlers, ...userHandlers, ...sharedHandlers);
  renderAt(`/admin/personas${path}`, (at) => <PersonaRoutes route={at.currentPath.replace(/^\/portal|\?.*$/g, "")} {...at} />);
  return sent;
}

type Sent = ReturnType<typeof open>;
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const toast = () => useToastState.getState().shown;
const patched = (sent: Sent, name: string) => sent.filter((s) => s.method === "PATCH" && s.path === `${PERSONAS}/${name}`).map((s) => s.body);
const inForm = async (name: string) => within(await screen.findByRole("dialog", { name }));
const bar = () => screen.findByRole("region", { name: "Changes that are not saved" });
async function menu(of: string, item: string) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

it("lists the personas by how many people have them, and finds one", async () => {
  open();
  await screen.findByRole("row", { name: /Store Manager/ });
  expect(screen.getAllByRole("row")[1]).toHaveTextContent("Store Manager");
  expect(screen.getByRole("row", { name: /Nightly imports/ })).toHaveTextContent("48 API keys");
  fireEvent.change(screen.getByRole("searchbox"), { target: { value: "seasonal" } });
  await waitFor(() => expect(screen.queryByRole("row", { name: /Store Manager/ })).toBeNull());
  expect(screen.getByRole("row", { name: /Seasonal staff/ })).toBeInTheDocument();
});

it("makes a persona with the rules of another one, and not its roles", async () => {
  const sent = open();
  await menu("Actions for Data Engineer", "Make a copy…");
  const form = await inForm("New persona");
  expect(form.getByLabelText(/^Name/)).toHaveValue("Copy of Data Engineer");
  fireEvent.change(form.getByLabelText(/^Name/), { target: { value: "Night shift" } });
  fireEvent.click(form.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(sent.find((s) => s.path === `${PERSONAS}/new`)?.body).toMatchObject({ name: "night-shift", display_name: "Night shift", from: "data-engineer", roles: [] }));
  expect(await screen.findByRole("heading", { level: 1, name: "Night shift" })).toBeInTheDocument();
});

it("keeps a new persona on the page when its name was taken meanwhile", async () => {
  open("", http.post(`${PERSONAS}/new`, () => HttpResponse.json({ detail: "Someone added a persona with this name a moment ago. Type another name." }, { status: 409 })));
  await press("New persona");
  const form = await inForm("New persona");
  fireEvent.change(form.getByLabelText(/^Name/), { target: { value: "Night shift" } });
  fireEvent.click(form.getByRole("button", { name: "Create" }));
  expect(await form.findByText(/The persona was not created: Someone added/)).toBeInTheDocument();
  expect(form.getByLabelText(/^Name/)).toHaveValue("Night shift");
  expect(toast()).toBeNull();
});

it("says who gets a new persona at once because a deleted one had its short name", async () => {
  const references = { secrets: { named: ["crm-token"], unrestricted: 6 }, script_grants: 0, script_versions: 0, prompts: 0, shares: 2, webhook_sources: [], endpoints: [], api_keys: 0, people: ["dana@example.com", "sam@example.com"] };
  open("", http.get(`${PERSONAS}/name-available`, ({ request }) => HttpResponse.json({ available: true, references: new URL(request.url).searchParams.get("name") === "night-shift" ? references : undefined })));
  await press("New persona");
  const form = await inForm("New persona");
  fireEvent.change(form.getByLabelText(/^Name/), { target: { value: "Night shift" } });
  expect(await form.findByText("2 people had a persona with this name and get this one at once.")).toBeInTheDocument();
  expect(form.getByText(/This one also gets what that one had: 1 secret it may use and 2 items shared with it\./)).toBeInTheDocument();
  fireEvent.change(form.getByLabelText(/^Name/), { target: { value: "Late shift" } });
  await waitFor(() => expect(form.queryByText(/get this one at once/)).toBeNull());
});

it("says who loses the persona before one of its roles is taken away, by name", async () => {
  const sent = open("/data-engineer");
  await press("Change the roles that give it");
  const form = await inForm("Roles that give it");
  fireEvent.click(form.getByRole("button", { name: /Remove data_engineer/ }));
  expect(await form.findByText("Lisa Chang loses the persona.")).toBeInTheDocument();
  expect(form.getByText(/It gives 9 tools and 8 connections\. Who loses it keeps only what another persona of theirs allows/)).toBeInTheDocument();
  expect(patched(sent, "data-engineer")).toEqual([]);
  fireEvent.click(form.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(toast()?.text).toBe("The roles are saved"));
  expect(patched(sent, "data-engineer")).toEqual([{ roles: [] }]);
});

it("names the first of many who lose it, and says how many more", async () => {
  const some = ["Dana Reyes", "Sam Ortiz", "Ben Both", "Ida Moe", "Kim Roe"].map((name) => ({ name, email: `${name[0]!.toLowerCase()}@example.com` }));
  open("/data-engineer", http.post(`${PERSONAS}/data-engineer/check`, () => HttpResponse.json({ people: 0, gain: 1, gain_first: [{ name: "ola@example.com", email: "ola@example.com" }], lose: 7, lose_first: some, by_hand: 0, before_administrator: [], from_file: [] })));
  await press("Change the roles that give it");
  const form = await inForm("Roles that give it");
  fireEvent.click(form.getByRole("button", { name: /Remove data_engineer/ }));
  expect(await form.findByText("Dana Reyes, Sam Ortiz, Ben Both and 4 more lose the persona. ola@example.com gets the persona.")).toBeInTheDocument();
});

it("marks in the picker who was added by hand already, and names those it adds", async () => {
  open("/inventory-analyst/people");
  await press("Add people");
  const box = await screen.findByRole("combobox", { name: /^People/ });
  fireEvent.click(box);
  fireEvent.change(box, { target: { value: "park" } });
  await waitFor(() => expect(screen.getByRole("option", { name: /David Park/ })).toHaveTextContent("Added by hand already"));
  expect(screen.getByRole("option", { name: /David Park/ })).toHaveAttribute("aria-disabled", "true");
  fireEvent.change(box, { target: { value: "lisa" } });
  fireEvent.click(await screen.findByRole("option", { name: /Lisa Chang/ }));
  expect(await screen.findByText(/^Lisa Chang can then use/)).toBeInTheDocument();
});

it("does not let the last administrator be taken away", async () => {
  const sent = open("/admin", http.post(`${PERSONAS}/admin/check`, () => HttpResponse.json({ refused: "Nobody would be an administrator. Add the persona to someone else first.", people: 0, gain: 0, lose: 2 })));
  await press("Change the roles that give it");
  const form = await inForm("Roles that give it");
  fireEvent.click(form.getByRole("button", { name: /Remove admin/ }));
  expect(await form.findByText("This cannot be saved.")).toBeInTheDocument();
  fireEvent.click(form.getByRole("button", { name: "Save" }));
  expect(patched(sent, "admin")).toEqual([]);
});

it("says what making it external takes away", async () => {
  open("/data-engineer");
  await press("Change the name, description and for whom it is");
  const form = await inForm("Change the persona");
  fireEvent.click(form.getByRole("radio", { name: /^External people/ }));
  expect(await form.findByText(/They lose every tool, connection and API/)).toBeInTheDocument();
});

it("says who would lose access before it deletes a persona, and leaves it when the question is closed", async () => {
  const sent = open();
  await menu("Actions for Seasonal staff", "Delete…");
  const ask = within(await screen.findByRole("dialog", { name: "Delete “Seasonal staff”?" }));
  expect(await ask.findByText(/Maximiliana.* loses it\. They have or get another one\./)).toBeInTheDocument();
  fireEvent.click(ask.getByRole("button", { name: "Keep it" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(sent.some((s) => s.method === "DELETE")).toBe(false);
  await menu("Actions for Seasonal staff", "Delete…");
  fireEvent.click(await within(await screen.findByRole("dialog")).findByRole("button", { name: "Delete" }));
  await waitFor(() => expect(toast()?.text).toBe("“Seasonal staff” was deleted"));
  await waitFor(() => expect(screen.queryByRole("row", { name: /Seasonal staff/ })).toBeNull());
});

it("cannot delete while it is not known who loses access", async () => {
  open("", http.get(`${PERSONAS}/seasonal-staff/removal`, () => HttpResponse.json({ detail: "no" }, { status: 400 })));
  await menu("Actions for Seasonal staff", "Delete…");
  const ask = within(await screen.findByRole("dialog"));
  expect(await ask.findByText("Who would lose access is not known.")).toBeInTheDocument();
  expect(ask.queryByRole("button", { name: "Delete" })).toBeNull();
});

it("shows why each person has it, and what they have without it", async () => {
  const sent = open("/data-engineer/people");
  expect(await screen.findByRole("row", { name: /Lisa Chang/ })).toHaveTextContent("By the role data_engineer");
  const other = screen.getByRole("row", { name: /Maximiliana/ });
  expect(other).toHaveTextContent("Added by Lisa Chang");
  fireEvent.keyDown(within(other).getByRole("button", { name: /^Actions for/ }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: "Remove from this persona…" }));
  const ask = within(await screen.findByRole("dialog"));
  expect(ask.getByText(/They still have “Regional Director” and “Seasonal staff”/)).toBeInTheDocument();
  fireEvent.click(ask.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(screen.queryByRole("row", { name: /Maximiliana/ })).toBeNull());
  expect(sent.filter((s) => s.method === "DELETE")).toHaveLength(1);
  toast()?.undo?.();
  expect(await screen.findByRole("row", { name: /Maximiliana/ })).toBeInTheDocument();
});

it("shows what a denied tool changes, and nothing is stored before Save", async () => {
  const sent = open("/data-engineer/tools");
  await press(/^Databases/);
  fireEvent.click(within(await screen.findByRole("radiogroup", { name: /Browse the warehouse/ })).getByRole("radio", { name: "Deny" }));
  const unsaved = within(await bar());
  expect(unsaved.getByRole("status")).toHaveTextContent("Not saved yet: 1 tool less for up to 2 people");
  await waitFor(() => expect(unsaved.getByRole("status")).toHaveTextContent(/for up to 2 people: Lisa Chang and Maximiliana/));
  fireEvent.click(unsaved.getByRole("button", { name: "Show what changes" }));
  expect(unsaved.getByText("Browse the warehouse")).toBeInTheDocument();
  expect(patched(sent, "data-engineer")).toEqual([]);
  fireEvent.click(unsaved.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(screen.queryByRole("region", { name: "Changes that are not saved" })).toBeNull());
  expect(patched(sent, "data-engineer")).toMatchObject([{ rules: { deny_tools: expect.arrayContaining(["trino_browse"]) as string[] } }]);
});

it("keeps the changed rules when they were not saved, and gives discarded ones back", async () => {
  open("/data-engineer/tools", http.patch(`${PERSONAS}/data-engineer`, () => HttpResponse.json({ detail: "the database is full" }, { status: 500 })));
  await press(/^Databases/);
  const deny = async () => within(await screen.findByRole("radiogroup", { name: /Browse the warehouse/ })).getByRole("radio", { name: "Deny" });
  fireEvent.click(await deny());
  fireEvent.click(within(await bar()).getByRole("button", { name: "Save" }));
  expect(await screen.findByText(/the database is full Your changes are still here/)).toBeInTheDocument();
  expect(await deny()).toBeChecked();
  await press("Discard changes");
  await waitFor(async () => expect(await deny()).not.toBeChecked());
  toast()?.undo?.();
  await waitFor(async () => expect(await deny()).toBeChecked());
});

it("asks which rules to keep when someone else saved first", async () => {
  let first = true;
  open("/data-engineer/tools", http.patch(`${PERSONAS}/data-engineer`, () => {
    if (!first) return undefined;
    first = false;
    mockAccess.personas = mockAccess.personas.map((p) => (p.name === "data-engineer" ? { ...p, deny_tools: ["s3_object"], version: p.version + 1 } : p));
    return undefined;
  }));
  await press(/^Databases/);
  fireEvent.click(within(await screen.findByRole("radiogroup", { name: /Browse the warehouse/ })).getByRole("radio", { name: "Deny" }));
  fireEvent.click(within(await bar()).getByRole("button", { name: "Save" }));
  expect(await screen.findByRole("button", { name: /Keep mine|Keep my/ })).toBeInTheDocument();
  expect(toast()).toBeNull();
});

it("narrows an API to reading, and names what closes", async () => {
  const sent = open("/data-engineer/api");
  fireEvent.click(within((await screen.findAllByRole("radiogroup", { name: /acme-billing-api/ }))[0]!).getByRole("radio", { name: "Only reading" }));
  const unsaved = within(await bar());
  expect(unsaved.getByRole("status")).toHaveTextContent(/acme-billing-api: \d+ operations less for up to 2 people/);
  fireEvent.click(unsaved.getByRole("button", { name: "Show what changes" }));
  expect(unsaved.getByText(/Create an invoice/)).toBeInTheDocument();
  fireEvent.click(unsaved.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(patched(sent, "data-engineer")).toMatchObject([{ api_routes: [{ connection: "acme-billing-api", methods: ["GET", "HEAD"] }] }]));
});

it("shows in the summary what a closed part of the portal takes away", async () => {
  const sent = open("/data-engineer/portal");
  await screen.findByText("Can change");
  fireEvent.click(within(screen.getByRole("radiogroup", { name: "Knowledge" })).getByRole("radio", { name: "No access" }));
  expect(screen.getByText("No longer: Knowledge")).toBeInTheDocument();
  expect(screen.getByText("New: Knowledge")).toBeInTheDocument();
  fireEvent.click(within(await bar()).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(patched(sent, "data-engineer")).toMatchObject([{ portal: { portal: { knowledge: "none" } } }]));
});

it("says of external people that no rule about tools counts, and shows only what can be given", async () => {
  open("/delivery-partner/portal");
  expect(await screen.findByText("Always closed to external people")).toBeInTheDocument();
  expect(screen.queryByRole("radiogroup", { name: "Knowledge" })).toBeNull();
  expect(await screen.findByText(/^No tool at all/)).toBeInTheDocument();
});

it("compares two personas, and says when one is not there", async () => {
  open("/compare?a=data-engineer&b=store-manager");
  expect(await screen.findByRole("heading", { level: 1, name: "Data Engineer and Store Manager" })).toBeInTheDocument();
  expect(screen.getAllByText("Only Data Engineer").length).toBeGreaterThan(0);
  cleanup();
  open("/nobody-here");
  expect(await screen.findByText("This persona was not found")).toBeInTheDocument();
});

it("says that the list did not load, and reads it again", async () => {
  let fail = true;
  open("", http.get(`${PERSONAS}/list`, () => (fail ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined)));
  expect(await screen.findByText("Personas could not be loaded", undefined, { timeout: 8000 })).toBeInTheDocument();
  fail = false;
  await press("Try again");
  expect(await screen.findByRole("row", { name: /Store Manager/ })).toBeInTheDocument();
});
