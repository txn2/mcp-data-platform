import { configure, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockResetSecrets } from "@/mocks/data/secrets";
import { connectionListHandlers } from "@/mocks/handlers/connectionList";
import { personaHandlers } from "@/mocks/handlers/personas";
import { secretHandlers } from "@/mocks/handlers/secrets";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { AdminSecretRoutes } from "./AdminSecretRoutes";
import { wrongName } from "./NewSecret";

// A page is loaded when it is opened, which takes longer while other tests run.
configure({ asyncUtilTimeout: 4000 });

const SECRETS = "/api/v1/admin/secrets";

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  mockResetSecrets();
  Object.defineProperty(navigator, "clipboard", { value: { writeText: vi.fn(async () => undefined) }, configurable: true });
});
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.removeItem("mock-no-secret-key");
});

function open(path = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...secretHandlers, ...connectionListHandlers, ...personaHandlers, ...sharedHandlers);
  renderAt(`/admin/secrets${path}`, (at) => <AdminSecretRoutes route={at.currentPath.replace(/^\/portal|\?.*$/g, "")} {...at} />);
  return sent;
}

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const toast = () => useToastState.getState().shown;
const bodies = (sent: { method: string; path: string; body?: unknown }[], method: string, path: string) => sent.filter((s) => s.method === method && s.path === path).map((s) => s.body);

async function menu(of: string, item: string) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}
async function sendThrough(connection: string) {
  const box = screen.getByRole("combobox", { name: /^Where it may be sent/ });
  fireEvent.click(box);
  fireEvent.change(box, { target: { value: connection } });
  fireEvent.click(await screen.findByRole("option", { name: new RegExp(connection) }));
}

it("says which secrets need a value and what does not work, and shows only those", async () => {
  open();
  expect(await screen.findByText(/One name is used, but no secret is saved under it\. 2 secrets wait for a value\. Until then, acme-shipping/)).toBeInTheDocument();
  await press("Show them");
  expect(await screen.findByRole("row", { name: /acme-shipping-key/ })).toHaveTextContent(/Waiting.*acme-shipping needs it/);
  expect(await screen.findByRole("row", { name: /supplier-fax-key/ })).toHaveTextContent("Not stored");
  expect(screen.queryByRole("row", { name: /billing_api_key/ })).toBeNull();
});

it("saves a new secret, never shows its value again, and names what is wrong first", async () => {
  const sent = open();
  await press("New secret");
  const sheet = await screen.findByRole("dialog", { name: "New secret" });
  fireEvent.click(within(sheet).getByRole("button", { name: "Save the secret" }));
  expect((await within(sheet).findAllByText("Enter the value.")).length).toBeGreaterThan(0);
  expect(within(sheet).getAllByText("Choose at least one connection.").length).toBeGreaterThan(0);
  type(/^Name/, "warehouse-key");
  type(/^Value/, "s3cret-value");
  await sendThrough("acme-warehouse");
  fireEvent.click(within(sheet).getByRole("button", { name: "Save the secret" }));
  expect(await screen.findByRole("heading", { name: "warehouse-key", level: 1 })).toBeInTheDocument();
  expect(bodies(sent, "PUT", `${SECRETS}/warehouse-key`)).toEqual([{ description: "", allow_connections: ["acme-warehouse"], allow_personas: [], kind: "value", value: "s3cret-value" }]);
  expect(document.body.textContent).not.toContain("s3cret-value");
});

it("opens the form of an old link, filled with the name that is missing", async () => {
  open("/new?name=supplier-fax-key");
  expect(await screen.findByLabelText(/^Name/)).toHaveValue("supplier-fax-key");
});

it("keeps what was typed when the server refuses", async () => {
  open("/new?name=warehouse-key", http.put(`${SECRETS}/:name`, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 500 })));
  await screen.findByLabelText(/^Name/);
  fireEvent.click(screen.getByRole("radio", { name: "Later" }));
  await sendThrough("acme-warehouse");
  await press("Save without a value");
  expect(await screen.findByText(/The secret was not saved: the database did not answer/)).toBeInTheDocument();
  expect(screen.getByLabelText(/^Name/)).toHaveValue("warehouse-key");
  expect(toast()).toBeNull();
});

it("shows where a waiting secret may be sent before its value is entered", async () => {
  const sent = open("/acme-shipping-key");
  expect(await screen.findByText("This secret has no value yet, so acme-shipping does not work.")).toBeInTheDocument();
  await press("Enter the value…");
  const sheet = await screen.findByRole("dialog", { name: /Enter the value/ });
  expect(within(sheet).getByRole("list", { name: "Where the value may be sent" })).toHaveTextContent("acme-shipping.example.com/v1");
  type(/^Value/, "ship-123456");
  fireEvent.click(within(sheet).getByRole("button", { name: "Save the value" }));
  await waitFor(() => expect(toast()?.text).toBe("The value is saved. acme-shipping can use it now."));
  expect(bodies(sent, "PUT", `${SECRETS}/acme-shipping-key/value`)).toEqual([{ kind: "value", value: "ship-123456" }]);
  expect(await screen.findByText("Works")).toBeInTheDocument();
});

it("says who loses a secret before a destination is taken away, and takes it back", async () => {
  open("/shop-key");
  await press("Change where it may be sent");
  const sheet = await screen.findByRole("dialog", { name: /Where it may be sent/ });
  expect(within(sheet).queryByText("acme-shop uses it now.")).toBeNull();
  fireEvent.click(within(sheet).getByRole("button", { name: "Remove acme-shop" }));
  expect(within(sheet).getByText("acme-shop uses it now.")).toBeInTheDocument();
  fireEvent.click(within(sheet).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(toast()?.text).toMatch(/^Where it may be sent is changed\. .*cannot use it\.$/));
  expect(await screen.findByText("Not everything that uses it can still use it:")).toBeInTheDocument();
  toast()!.undo!();
  await waitFor(() => expect(screen.queryByText("Not everything that uses it can still use it:")).toBeNull());
});

it("asks which to keep when someone else changed the same part first", async () => {
  open("/shop-key");
  await press("Change the description");
  fireEvent.change(await screen.findByLabelText(/^What it is/), { target: { value: "Mine" } });
  const { version } = (await (await fetch(`${SECRETS}/shop-key`)).json()) as { version: string };
  await fetch(`${SECRETS}/shop-key`, { method: "PATCH", headers: { "Content-Type": "application/json", "If-Match": `"${version}"` }, body: JSON.stringify({ description: "Theirs" }) });
  await press("Save");
  expect(await screen.findByText(/Theirs/)).toBeInTheDocument();
  expect(screen.getByLabelText(/^What it is/)).toHaveValue("Mine");
  await press("Keep mine");
  await press("Save");
  await waitFor(() => expect(toast()?.text).toBe("The description is changed"));
  expect(await screen.findByText("Mine")).toBeInTheDocument();
});

it("warns that a limit stops the connections that sign in with it", async () => {
  open("/shop-key");
  await press("Change who can use it");
  fireEvent.click(await screen.findByRole("radio", { name: /Only some personas/ }));
  expect(screen.getByText("acme-shop signs in with it.")).toBeInTheDocument();
  expect(screen.getByText("Nightly export uses it.")).toBeInTheDocument();
  await press("Save");
  expect((await screen.findAllByText("Choose at least one persona.")).length).toBeGreaterThan(0);
});

it("shows the code of the moment only when asked, for as long as it works", async () => {
  open("/portal_mfa");
  await press("Show the current code");
  expect(await screen.findByText(/^\d{3} \d{3}$/)).toBeInTheDocument();
  expect(screen.getByText(/for \d+ more seconds?/)).toBeInTheDocument();
});

it("names what stops before it deletes one, and says so after", async () => {
  open("/shop-key");
  await menu("More for this secret", "Delete…");
  const ask = await screen.findByRole("dialog", { name: "Delete the secret “shop-key”?" });
  expect(ask).toHaveTextContent("The connection acme-shop: every call is refused.");
  expect(ask).toHaveTextContent("The value cannot be brought back.");
  fireEvent.click(within(ask).getByRole("button", { name: "Delete" }));
  expect(await screen.findByText("This secret was deleted")).toBeInTheDocument();
  expect(toast()?.text).toBe("The secret “shop-key” is deleted. acme-shop still needs one with this name");
});

it("deletes several, and leaves out the ones that belong to an application", async () => {
  const sent = open("?q=supplier");
  for (const name of ["supplier-1-key", "supplier-2-key", "app/store-app/supplier-account"]) fireEvent.click(await screen.findByRole("checkbox", { name: `Select ${name}` }));
  await menu("More", "Delete…");
  const ask = await screen.findByRole("dialog", { name: "Delete 2 secrets?" });
  expect(ask).toHaveTextContent("app/store-app/supplier-account is left out");
  fireEvent.click(within(ask).getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(toast()?.text).toBe("2 secrets deleted."));
  expect(bodies(sent, "POST", `${SECRETS}/bulk`)).toEqual([{ action: "delete", ids: ["supplier-1-key", "supplier-2-key"] }]);
});

it("offers no new secret on a server that cannot encrypt one", async () => {
  localStorage.setItem("mock-no-secret-key", "1");
  open();
  expect(await screen.findByText("No value can be saved.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "New secret" })).toBeNull();
});

it.each([["Shop", "Use lower case letters only."], ["a key", "A name has no spaces. Use - instead."], ["-key", /begin with/], ["shop.key_1", /^$/]])("judges the name %s", (name, why) => expect(wrongName(name)).toMatch(why));

it("says how long a value still works, with the day", async () => {
  open("/carrier-token");
  expect(await screen.findByText(/^Runs out in \d+ days$/)).toBeInTheDocument();
  expect(screen.getByText(/^Its value runs out in \d+ days, on \w+ \d+/)).toBeInTheDocument();
});
