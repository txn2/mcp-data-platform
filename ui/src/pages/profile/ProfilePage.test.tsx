import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { AccessSource, Account } from "@/api/portal/hooks/account";
import { mockOwn, mockResetOwn } from "@/mocks/data/ownSettings";
import { handlers } from "@/mocks/handlers";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { renderWithQuery, serve } from "@/test/serve";
import { ProfilePage } from "./ProfilePage";
import { whereFrom } from "./words";

const API = "/api/v1/portal";
const problem = (status: number, detail: string) => HttpResponse.json({ detail }, { status });

beforeEach(() => {
  signIn("sarah.chen@example.com", false);
  localStorage.setItem("mock-persona", "analyst");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  mockResetOwn();
});

const onNavigate = vi.fn();
function open(...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderWithQuery(<ProfilePage onNavigate={onNavigate} />);
  return sent;
}
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));

describe("the account", () => {
  it("says what each persona opens and where they come from", async () => {
    open();
    const persona = (await screen.findByText("Data Engineer")).closest("li")!;
    expect(persona).toHaveTextContent(/Sections: APIs, Assets/);
    expect(screen.getByText("Some are set by your organization’s sign-in, others by an administrator.")).toBeInTheDocument();
    expect(screen.getByText("with your organization’s sign-in")).toBeInTheDocument();
    expect(screen.queryByText("User ID")).not.toBeInTheDocument();
    await press("Show support details");
    expect(screen.getByText("User ID")).toBeInTheDocument();
    await press("Email settings");
    expect(onNavigate).toHaveBeenCalledWith("/settings");
  });

  it("says so when the personas could not be loaded, and keeps the rest", async () => {
    open(http.get(`${API}/me/account`, () => problem(500, "down")));
    expect(await screen.findByText("Your access could not be loaded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(screen.getByText("Your account")).toBeInTheDocument();
  });

  it("says that there is no persona yet", async () => {
    open(http.get(`${API}/me/account`, () => HttpResponse.json({ email: "", primary_email: "", personas: [], source: "identity_provider", signed_in_with: "api_key", addresses: [], notify_to: "" } satisfies Account)));
    expect(await screen.findByText("You do not have a persona yet,")).toBeInTheDocument();
    expect(screen.getByText("with an API key")).toBeInTheDocument();
  });

  it("sends an administrator to Users instead of asking", async () => {
    signIn("sarah.chen@example.com", true);
    open();
    await press("Users");
    expect(onNavigate).toHaveBeenCalledWith("/admin/users");
    expect(screen.queryByRole("button", { name: /Request more access/ })).not.toBeInTheDocument();
  });

  it("signs out", async () => {
    const logout = vi.fn();
    useAuthStore.setState({ logout });
    open();
    await press("Sign out");
    expect(logout).toHaveBeenCalled();
  });

  it("names every source of a persona", () => {
    const from = (...of: (AccessSource | AccessSource[])[]) => whereFrom({ personas: of.map((s) => ({ sources: [s].flat() })) });
    expect(from("identity_provider", "identity_provider")).toBe("Set by your organization’s sign-in.");
    expect(from("api_key")).toBe("Set by the roles of the API key you signed in with.");
    expect(from("assigned", "default")).toBe("Set by an administrator.");
    expect(from("default")).toBe("");
    expect(from("assigned", "identity_provider")).toBe("Some are set by an administrator, others by your organization’s sign-in.");
    expect(from(["assigned", "identity_provider"])).toBe("Set by an administrator and by your organization’s sign-in.");
    expect(from(["assigned", "identity_provider"], "assigned")).toBe("Set by an administrator and by your organization’s sign-in, some of them by more than one.");
  });
});

describe("asking for more access", () => {
  it("sends what was written, and then shows that it waits", async () => {
    const sent = open();
    await press("Request more access…");
    const sheet = await screen.findByRole("dialog", { name: "Request more access" });
    fireEvent.change(await within(sheet).findByLabelText(/^Reason/), { target: { value: "The reports of the stores." } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Send request" }));
    expect(await within(await screen.findByRole("dialog")).findByText(/Requested/)).toBeInTheDocument();
    expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/access-requests/portal"))?.body).toMatchObject({ message: "The reports of the stores." });
    expect(screen.getByText("Your access request was sent. The answer appears in your Inbox.")).toBeInTheDocument();
  });
});

describe("the password of a mailbox", () => {
  const card = async (name: string) => (await screen.findByText(name)).closest<HTMLElement>("[data-slot=card]")!;
  const enter = async (password: string) => {
    const sheet = await screen.findByRole("dialog");
    fireEvent.change(within(sheet).getByLabelText(/^Mailbox password/, { selector: "input" }), { target: { value: password } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Save and test" }));
  };

  it("is asked for first, saved, tried, and never shown again", async () => {
    const sent = open();
    const box = await card("Supplier orders");
    expect(box).toHaveTextContent("Required");
    expect(box.compareDocumentPosition((await screen.findByText("Your access")).closest("[data-slot=card]")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(within(box).getByRole("button", { name: "Enter password…" }));
    await enter("example-only");
    expect(await within(box).findByText("Password saved")).toBeInTheDocument();
    expect(box).toHaveTextContent("An administrator still has to turn on reading for this mailbox.");
    expect(sent.filter((r) => r.path.includes("/mailbox-passwords/")).map((r) => [r.method, r.path])).toEqual([["PUT", `${API}/mailbox-passwords/Supplier%20orders`], ["POST", `${API}/mailbox-passwords/Supplier%20orders/try`]]);
    expect(document.body.innerHTML).not.toContain("example-only");
  });

  it("says that a new one replaced the old one and does not work", async () => {
    open();
    const box = await card("Applications");
    await waitFor(() => expect(box).toHaveTextContent(/Entered by Lisa Chang on/));
    fireEvent.click(within(box).getByRole("button", { name: "Replace password…" }));
    await enter("wrong one");
    expect(await within(box).findByText("The mail server rejected the password.")).toBeInTheDocument();
    expect(box).toHaveTextContent("Email cannot be read until you enter the correct password.");
  });

  it("tells a password that could not be tried from one that does not work", async () => {
    let tries = 0;
    open(http.post(`${API}/mailbox-passwords/:name/try`, () => (++tries === 1 ? problem(429, "Too many attempts. Try again in a minute.") : undefined)));
    const box = await card("Supplier orders");
    fireEvent.click(within(box).getByRole("button", { name: "Enter password…" }));
    await enter("example-only");
    expect(await within(box).findByText("The password was saved, but could not be tested.")).toBeInTheDocument();
    fireEvent.click(within(box).getByRole("button", { name: "Try again" }));
    expect(await within(box).findByText("Password saved")).toBeInTheDocument();
  });

  it("keeps what was typed when it was not saved", async () => {
    open(http.put(`${API}/mailbox-passwords/:name`, () => problem(500, "the connection was lost")));
    fireEvent.click(within(await card("Supplier orders")).getByRole("button", { name: "Enter password…" }));
    await enter("example-only");
    expect(await screen.findByText("The password could not be saved: the connection was lost")).toBeInTheDocument();
    expect(screen.getByLabelText(/^Mailbox password/, { selector: "input" })).toHaveValue("example-only");
  });

  it("does not send a password to another mailbox than the one shown", async () => {
    const sent = open();
    const box = await card("Supplier orders");
    fireEvent.click(within(box).getByRole("button", { name: "Enter password…" }));
    mockOwn.boxes = mockOwn.boxes.map((b) => (b.source === "Supplier orders" ? { ...b, host: "imap.other.example" } : b));
    await enter("example-only");
    expect(await within(box).findByText("The password could not be saved.")).toBeInTheDocument();
    expect(sent.find((r) => r.method === "PUT")?.body).toEqual({ password: "example-only", host: "imap.example.com", username: "orders@example.com" });
    expect(sent.some((r) => r.path.endsWith("/try"))).toBe(false);
    await waitFor(() => expect(box).toHaveTextContent("imap.other.example"));
    expect(document.body.innerHTML).not.toContain("example-only");
  });

  it("says that somebody else was asked", async () => {
    open(http.put(`${API}/mailbox-passwords/:name`, () => problem(403, "no")));
    const box = await card("Supplier orders");
    fireEvent.click(within(box).getByRole("button", { name: "Enter password…" }));
    await enter("example-only");
    expect(await within(box).findByText("Another person has been asked for this password.")).toBeInTheDocument();
    expect(within(box).queryByRole("button")).not.toBeInTheDocument();
  });

  it("does not come first when nothing is missing", async () => {
    mockOwn.boxes = mockOwn.boxes.filter((b) => b.set);
    open();
    const box = await card("Mailbox password");
    expect(box.compareDocumentPosition(screen.getByText("Your access").closest("[data-slot=card]")!) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
  });
});
