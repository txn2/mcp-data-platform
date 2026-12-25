import { configure, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockApiKeys, mockResetKeys } from "@/mocks/data/apiKeys";
import { apiKeyHandlers } from "@/mocks/handlers/apiKeys";
import { peopleHandlers } from "@/mocks/handlers/people";
import { personaHandlers } from "@/mocks/handlers/personas";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { KeysPage } from "./KeysPage";

// A page is loaded when it is opened, which takes longer while other tests run.
configure({ asyncUtilTimeout: 4000 });

const KEYS = "/api/v1/admin/api-keys";

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  mockResetKeys();
});
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

function open(search = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...apiKeyHandlers, ...personaHandlers, ...peopleHandlers, ...sharedHandlers);
  renderAt(`/admin/keys${search}`, (at) => <KeysPage {...at} />);
  return sent;
}

const openOne = (name: string, ...first: HttpHandler[]) => open(`?open=${encodeURIComponent(name)}`, ...first);
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const said = () => useToastState.getState().shown;
const kept = (name: string) => mockApiKeys.all.find((k) => k.name === name);

async function pick(field: string, choice: RegExp) {
  fireEvent.click(screen.getByRole("combobox", { name: field }));
  fireEvent.click(await screen.findByRole("option", { name: choice }));
}

async function menu(name: string, item: string) {
  fireEvent.keyDown(await button(`Actions for ${name}`), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

it("says which keys do not work, and why, in their rows", async () => {
  const sent = open();
  expect(await screen.findByText("6 keys do not work.")).toBeInTheDocument();
  expect(screen.getByRole("row", { name: /^Select Contractor import|Contractor import/ })).toHaveTextContent("Its owner has no persona");
  await press("Show them: 6 keys do not work");
  await waitFor(() => expect(sent.some((s) => s.path.includes("f.state=ended"))).toBe(true));
  expect(await screen.findByRole("row", { name: /courier-trial/ })).toHaveTextContent("Ended");
});

it("makes a key: the access is told first, the value is shown once, and closing without a copy asks", async () => {
  const sent = open();
  await press("New key");
  type(/^Name/, "loyalty-import");
  await pick("Persona", /Nightly imports/);
  expect(await screen.findByText(/Persona: Nightly imports\. \d+ of \d+ tools/)).toBeInTheDocument();
  expect(screen.getByLabelText("Ends")).toHaveTextContent("90 days");
  await press("Make the key");
  const once = await screen.findByRole("dialog", { name: "Your new key" });
  expect(once).toHaveTextContent("Copy the key now. It cannot be shown again.");
  expect(sent.find((s) => s.method === "POST" && s.path.endsWith("/api-keys"))?.body).toMatchObject({ name: "loyalty-import", persona: "nightly-imports", ends: "90d" });
  fireEvent.click(within(once).getByRole("button", { name: "Done" }));
  const ask = await screen.findByRole("alertdialog", { name: "Close without copying?" }).catch(() => screen.findByRole("dialog", { name: "Close without copying?" }));
  expect(ask).toHaveTextContent("You would have to replace it.");
  fireEvent.click(within(ask).getByRole("button", { name: "Go back" }));
  const write = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.assign(Object.create(navigator) as Navigator, { clipboard: { writeText: write } }));
  fireEvent.click(within(once).getByRole("button", { name: "Copy Key" }));
  await within(once).findByRole("button", { name: "Copied: Key" });
  expect(write).toHaveBeenCalledOnce();
  fireEvent.click(within(once).getByRole("button", { name: "Done" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("does not make a key that lacks something, and names it", async () => {
  const sent = open();
  await press("New key");
  await press("Make the key");
  expect(await screen.findByText("Type a name, such as nightly-export.")).toBeInTheDocument();
  expect(screen.getByText("Choose a persona.")).toBeInTheDocument();
  type(/^Name/, "Nightly export");
  expect(await screen.findByText("A name can have the letters a to z and A to Z, numbers, and . _ -.")).toBeInTheDocument();
  type(/^Name/, "partner-portal");
  expect(await screen.findByText("There is a key with this name already.")).toBeInTheDocument();
  expect(sent.some((s) => s.method === "POST" && s.path.endsWith("/api-keys"))).toBe(false);
});

it("keeps what was typed when the key was not made", async () => {
  open("", http.post(KEYS, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 503 })));
  await press("New key");
  type(/^Name/, "loyalty-import");
  await pick("Persona", /Nightly imports/);
  await press("Make the key");
  expect(await screen.findByText(/The key was not made: the database did not answer/)).toBeInTheDocument();
  expect(screen.getByLabelText(/^Name/)).toHaveValue("loyalty-import");
  expect(screen.queryByText("Your new key")).toBeNull();
});

it("follows its owner, or gets roles of its own, and says what that gives", async () => {
  const sent = openOne("stock-check");
  await press("Change…");
  const dialog = await screen.findByRole("dialog", { name: /Change the key/ });
  expect(within(dialog).getByRole("radio", { name: /Something else/ })).toBeChecked();
  fireEvent.click(within(dialog).getByRole("radio", { name: /The same as its owner/ }));
  expect(await within(dialog).findByText(/Until now: Inventory Analyst/)).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(kept("stock-check")?.roles).toEqual([]));
  expect(sent.find((s) => s.method === "PATCH" || s.method === "PUT")?.body).toEqual({ roles: [] });
  said()?.undo?.();
  await waitFor(() => expect(kept("stock-check")?.roles).toEqual(["inventory_analyst"]));
});

it("asks whose values go on when somebody else saved first", async () => {
  openOne("Nightly export");
  await press("Change…");
  type(/^What it is for/, "Writes the sales files at five");
  const k = kept("Nightly export")!;
  k.description = "Writes the sales files of all stores";
  k.version += 1;
  await press("Save");
  const clash = await screen.findByText(/Nothing of yours is saved yet/);
  expect(clash.parentElement).toHaveTextContent("Writes the sales files of all stores");
  await press("Keep mine");
  await press("Save");
  await waitFor(() => expect(kept("Nightly export")?.description).toBe("Writes the sales files at five"));
});

it("marks a key whose name is reserved, and says what to do", async () => {
  openOne("user:legacy-laptop");
  expect(await screen.findByText("Replace this key by one with another name.")).toBeInTheDocument();
  expect(screen.getByText(/Make a new key, give it to the program, and then delete this one/)).toBeInTheDocument();
});

it("replaces a key: the old one stops, and the new one is shown once", async () => {
  open("?q=nightly+export");
  await menu("Nightly export", "Replace the key…");
  const ask = await screen.findByRole("dialog", { name: "Replace the key “Nightly export”?" });
  expect(ask).toHaveTextContent("The one in use stops working at once");
  expect(ask).toHaveTextContent("312 calls in 7 days");
  fireEvent.click(within(ask).getByRole("button", { name: "Replace the key" }));
  expect(await screen.findByRole("dialog", { name: "The key is replaced" })).toHaveTextContent("Copy the key now.");
});

it("says that the old one still works when a key was not replaced", async () => {
  open("?q=nightly+export", http.post(`${KEYS}/:name/replace`, () => HttpResponse.json({ detail: "the connection dropped" }, { status: 503 })));
  await menu("Nightly export", "Replace the key…");
  fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Replace the key" }));
  expect(await screen.findByText(/The key was not replaced: the connection dropped\. The old one still works/)).toBeInTheDocument();
});

it("deletes several, tells which were in use, and leaves those of the file", async () => {
  open("?q=st");
  for (const name of ["Store tablet", "shop-sync", "stock-check"]) fireEvent.click(await screen.findByRole("checkbox", { name: `Select ${name}` }));
  fireEvent.keyDown(await button("More"), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: "Delete…" }));
  const ask = await screen.findByRole("dialog", { name: "Delete 2 keys?" });
  expect(ask).toHaveTextContent("2 of them were used in the last 7 days: Store tablet and stock-check");
  expect(ask).toHaveTextContent("One stays, because it is set in the configuration file.");
  fireEvent.click(within(ask).getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(kept("stock-check")).toBeUndefined());
  expect(kept("shop-sync")).toBeDefined();
  await waitFor(() => expect(said()?.text).toBe("2 keys deleted."));
});

it("only reads the keys of a server without a database", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open();
  expect(await screen.findByText(/This portal has no database to keep others/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "New key" })).toBeNull();
});

it("says so when the list cannot be read", async () => {
  open("", http.get(`${KEYS}/list`, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 403 })), http.get(KEYS, () => HttpResponse.json({ detail: "no" }, { status: 403 })));
  expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
});

it("counts the days while a key ends soon, and gives the day otherwise", async () => {
  open();
  fireEvent.change(await screen.findByRole("searchbox"), { target: { value: "Nightly export" } });
  const soon = await screen.findByRole("row", { name: /Nightly export/ });
  await waitFor(() => expect(screen.queryByRole("row", { name: /courier-trial/ })).toBeNull());
  expect(soon).toHaveTextContent("In 3 days");
  expect(soon).toHaveTextContent("Writes the sales files at night");
  fireEvent.change(screen.getByRole("searchbox"), { target: { value: "old-dashboard" } });
  expect(await screen.findByRole("row", { name: /old-dashboard/ })).toHaveTextContent("Nobody wrote what it is for");
});

it("finds the keys that need a decision, and confirms a person's key after saying what that does", async () => {
  const sent = open();
  expect(await screen.findByText("2 keys need a decision from you.")).toBeInTheDocument();
  await press("Show them: 2 keys need a decision from you");
  await waitFor(() => expect(sent.some((s) => s.path.includes("f.attention=unconfirmed"))).toBe(true));
  expect(await screen.findByRole("row", { name: /phone-sync/ })).toHaveTextContent("It has to be confirmed");
  expect(screen.getByRole("row", { name: /store-reports/ })).toHaveTextContent("Acts as itself now");
  await menu("phone-sync", "Confirm…");
  const ask = await screen.findByRole("dialog", { name: "Confirm the key “phone-sync”?" });
  expect(ask).toHaveTextContent("It works from then on as Marcus Johnson (marcus.johnson@example.com)");
  expect(sent.some((s) => s.path.endsWith("/confirm"))).toBe(false);
  fireEvent.click(within(ask).getByRole("button", { name: "Confirm the key" }));
  await waitFor(() => expect(said()?.text).toBe("The key “phone-sync” works now, for Marcus Johnson"));
  expect(sent.filter((s) => s.path.endsWith("/confirm")).map((s) => s.path)).toEqual([`${KEYS}/phone-sync/confirm`]);
  await waitFor(() => expect(screen.queryByRole("row", { name: /phone-sync/ })).toBeNull());
});

it("says why a key was not confirmed, and leaves it as it is", async () => {
  openOne("phone-sync", http.post(`${KEYS}/:name/confirm`, () => HttpResponse.json({ detail: "Nobody has signed in with this address yet." }, { status: 409 })));
  expect(await screen.findByText(/Ask Marcus Johnson whether the key is theirs\. If it is, confirm it\. If not, delete it\./)).toBeInTheDocument();
  await press("Confirm…");
  fireEvent.click(within(await screen.findByRole("dialog", { name: /^Confirm the key/ })).getByRole("button", { name: "Confirm the key" }));
  expect(await screen.findByText(/The key was not confirmed: Nobody has signed in with this address yet\./)).toBeInTheDocument();
  expect(kept("phone-sync")?.attention).toBe("unconfirmed");
});

it("tells whom a program's key acted as, and starts a key for that person", async () => {
  openOne("store-reports");
  expect(await screen.findByText(/This key acted as .* before and now acts as itself, store-reports@apikey\.local\./)).toBeInTheDocument();
  await press(/^Make a key for/);
  const form = await screen.findByRole("dialog", { name: "New key" });
  expect(within(form).getByRole("radio", { name: "A person" })).toBeChecked();
  expect(form).toHaveTextContent("Only people who have signed in can have a key.Lisa Chang");
});
