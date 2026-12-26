import { configure, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { oauthClientHandlers, resetOAuthClientsMock } from "@/mocks/handlers/oauthClients";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { OAuthClientsPage } from "./OAuthClientsPage";
import { wrongUri } from "./words";

// A page is loaded when it is opened, which takes longer while other tests run.
configure({ asyncUtilTimeout: 4000 });

const CLIENTS = "/api/v1/admin/oauth-clients";

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  resetOAuthClientsMock();
});
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

function open(search = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...oauthClientHandlers, ...sharedHandlers);
  renderAt(`/admin/oauth-clients${search}`, (at) => <OAuthClientsPage {...at} />);
  return sent;
}

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const said = () => useToastState.getState().shown;

async function menu(name: string, item: string) {
  fireEvent.keyDown(await button(`Actions for ${name}`), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

it("says who is signed in through each program, and when it was last used", async () => {
  open("?q=gemini");
  const row = await screen.findByRole("row", { name: /^Gemini/ });
  expect(row).toHaveTextContent("34");
  expect(row).toHaveTextContent("mcp_7f3k2a9c41d0e6b8");
  expect(row).toHaveTextContent("and 3 more");
  fireEvent.click(within(row).getByRole("link", { name: "Gemini" }));
  const sheet = await screen.findByRole("dialog", { name: /Gemini/ });
  expect(await within(sheet).findByText("34 people are signed in through it")).toBeInTheDocument();
  fireEvent.click(within(sheet).getByRole("button", { name: "Show all of them" }));
  expect(within(sheet).getAllByText(/^https:\/\/gemini/)).toHaveLength(4);
});

it("offers on each client only what the server accepts, and says why", async () => {
  open("?q=tablet");
  fireEvent.keyDown(await button("Actions for Store tablet"), { key: "Enter" });
  expect(await screen.findByRole("menuitem", { name: /Change….*configuration file/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("menuitem", { name: /Revoke….*First remove it from the configuration file/ })).toHaveAttribute("aria-disabled", "true");
});

it("registers a client and shows its ID and secret once", async () => {
  const sent = open();
  await press("Register a client");
  await press("Register");
  expect(await screen.findByText("Paste at least one address.")).toBeInTheDocument();
  type("Name", "Desk app");
  type("Redirect URI 1", "http://desk.example.com/cb");
  fireEvent.blur(screen.getByLabelText("Redirect URI 1"));
  expect(await screen.findByText("Redirect URI 1 has to start with https://. Only localhost can have http://.")).toBeInTheDocument();
  type("Redirect URI 1", "https://desk.example.com/cb");
  await press("Add another");
  await press("Register");
  const once = await screen.findByRole("dialog", { name: "The client is registered" });
  expect(sent.find((s) => s.path.endsWith("/oauth-clients") && s.method === "POST")?.body).toEqual({ name: "Desk app", redirect_uris: ["https://desk.example.com/cb"] });
  expect(within(once).getByRole("group", { name: "Client secret" })).toHaveTextContent("example-secret-shown-once");
  fireEvent.click(within(once).getByRole("button", { name: "Done" }));
  expect(await screen.findByText("Close without copying?")).toBeInTheDocument();
});

it("says what the server refuses, and keeps what was typed", async () => {
  open();
  await press("Register a client");
  type("Name", "Desk app");
  type("Redirect URI 1", "https://desk..example.com/cb");
  await press("Register");
  expect(await screen.findByText(/The client was not registered: the server name of/)).toBeInTheDocument();
  expect(screen.getByLabelText("Redirect URI 1")).toHaveValue("https://desk..example.com/cb");
});

it("says which addresses go away, and takes a change back", async () => {
  open("?q=gemini");
  await menu("Gemini", "Change…");
  await press("Remove redirect URI 4");
  expect(await screen.findByText("One address goes away.")).toBeInTheDocument();
  await press("Save");
  await waitFor(() => expect(said()?.text).toBe("The client is changed. It counts from the next sign-in."));
  expect(await screen.findByText("and 2 more")).toBeInTheDocument();
  said()?.undo?.();
  expect(await screen.findByText("and 3 more")).toBeInTheDocument();
});

it("asks before a new secret, and shows it once", async () => {
  open("?q=gemini");
  await menu("Gemini", "New secret…");
  const ask = await screen.findByRole("dialog", { name: "Make a new secret for “Gemini”?" });
  expect(ask).toHaveTextContent("The one in use stops working at once.");
  fireEvent.click(within(ask).getByRole("button", { name: "Make a new secret" }));
  expect(await screen.findByRole("dialog", { name: "The new secret" })).toHaveTextContent("example-secret-made-again");
});

it("says how many people a revoked client signs out", async () => {
  open("?q=gemini");
  await menu("Gemini", "Revoke…");
  const ask = await screen.findByRole("dialog", { name: "Revoke “Gemini”?" });
  expect(ask).toHaveTextContent("34 people are signed in through it. All of them are signed out at the next request");
  fireEvent.click(within(ask).getByRole("button", { name: "Revoke" }));
  await waitFor(() => expect(said()?.text).toBe("“Gemini” is revoked"));
  await waitFor(() => expect(screen.getByRole("row", { name: /^Gemini/ })).toHaveTextContent("Revoked"));
});

it("does not say revoked when it was not", async () => {
  open("?q=gemini", http.delete(`${CLIENTS}/:id`, () => HttpResponse.json({ detail: "the connection dropped" }, { status: 503 })));
  await menu("Gemini", "Revoke…");
  fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Revoke" }));
  expect(await screen.findByText(/The client was not revoked: the connection dropped/)).toBeInTheDocument();
  expect(said()).toBeNull();
});

it("offers nothing while sign-in through clients is turned off, and names the setting", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open("?q=gemini");
  expect(await screen.findByText("Sign-in through OAuth clients is turned off.")).toBeInTheDocument();
  expect(screen.getByText("oauth.enabled")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Register a client" })).toBeNull();
  fireEvent.keyDown(await button("Actions for Gemini"), { key: "Enter" });
  expect(await screen.findByRole("menuitem", { name: "Copy the client ID" })).toBeInTheDocument();
  expect(screen.queryByRole("menuitem", { name: /Revoke/ })).toBeNull();
});

it.each([
  ["https://app.example.com/callback", ""],
  ["http://localhost:33418/callback", ""],
  ["cursor://example/callback", ""],
  ["https://*.example.com/callback", "can have no *. It has to be one address."],
  ["https://app.example.com/#here", "can have no spaces, backslashes or #."],
  ["https://jane@app.example.com/", "can have no user name."],
  ["http://app.example.com/callback", "has to start with https://. Only localhost can have http://."],
  ["javascript:alert(1)", "cannot start with javascript:."],
  ["app.example.com/callback", "has to be a whole address, such as https://app.example.com/callback."],
])("checks the address %s", (uri, why) => expect(wrongUri(uri)).toBe(why));
