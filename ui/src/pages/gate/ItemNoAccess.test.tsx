import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { NoAccess } from "./ItemNoAccess";

const CLOSED = { has_access: false, name: "Weekly sales", owner_email: "priya@example.com" };
const PENDING = { id: "r1", target_type: "asset", target_id: "a1", requester_email: "sam@example.com", owner_email: "priya@example.com", message: "For Monday.", status: "pending", created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 5 * 86_400_000).toISOString() };

/** What the server says, by method. */
let page: { status: number; body: unknown };
let post: { status: number; body: unknown };
let sent: unknown[];

beforeEach(() => {
  page = { status: 200, body: CLOSED };
  post = { status: 201, body: PENDING };
  sent = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith("/users/names")) return new Response(JSON.stringify({ names: { "priya@example.com": "Priya Shah" } }), { status: 200 });
    if (init?.method === "DELETE") {
      page.body = CLOSED;
      return new Response(JSON.stringify({ undo: { id: "u1", until: "" } }), { status: 200 });
    }
    if (init?.method === "POST") sent.push(JSON.parse(String(init.body)));
    const { status, body } = init?.method === "POST" ? post : page;
    return new Response(JSON.stringify(body), { status });
  }));
  useAuthStore.setState({ user: { user_id: "u1", email: "sam@example.com", roles: [], is_admin: false }, authMethod: "cookie", sessionExpired: false });
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={queries}><NoAccess type="asset" id="a1" onNavigate={vi.fn()} /></QueryClientProvider>);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null, authMethod: null });
});

const write = async (text: string) => fireEvent.change(await screen.findByLabelText(/Why do you need access/), { target: { value: text } });
const ask = () => fireEvent.click(screen.getByRole("button", { name: "Ask for access" }));

describe("NoAccess", () => {
  it("does not say that the owner left when a person from outside is not told who it is", async () => {
    page.body = { ...CLOSED, owner_email: "", last: { ...PENDING, owner_email: "", status: "declined", decided_at: new Date().toISOString() } };
    expect(await screen.findByText(/It belongs to somebody else\./)).toBeInTheDocument();
    expect(await screen.findByText(/The owner reads it\./)).toBeInTheDocument();
    expect(screen.getByText(/It was declined/)).toBeInTheDocument();
  });

  it("says whose it is, sends what was written, and then what happens next", async () => {
    await write("  For Monday.  ");
    fireEvent.click(screen.getByRole("radio", { name: "To change it too" }));
    expect(await screen.findByText(/It belongs to Priya Shah. You are signed in as sam@example.com./)).toBeInTheDocument();
    expect(hasUnsavedChanges()).toBe(true);
    page.body = { ...CLOSED, pending: { ...PENDING, wanted: "editor" } };
    ask();
    expect(await screen.findByText("You asked just now, to change it.")).toBeInTheDocument();
    expect(sent).toEqual([{ message: "For Monday.", wanted: "editor" }]);
    expect(screen.getByText("You wrote: “For Monday.”")).toBeInTheDocument();
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("takes the request back, and keeps what was written", async () => {
    await write("For Monday.");
    page.body = { ...CLOSED, pending: PENDING };
    ask();
    fireEvent.click(await screen.findByRole("button", { name: "Take it back" }));
    await waitFor(() => expect(screen.getByLabelText(/Why do you need access/)).toHaveValue("For Monday."));
    expect(screen.getByRole("button", { name: "Ask for access" })).toBeInTheDocument();
  });

  it("says why the last request was declined, and lets the person ask again", async () => {
    cleanup();
    page.body = { ...CLOSED, last: { ...PENDING, status: "declined", decided_by: "priya@example.com", decided_at: new Date().toISOString(), reason: "Only for finance." } };
    render(<QueryClientProvider client={new QueryClient()}><NoAccess type="asset" id="a5" onNavigate={vi.fn()} /></QueryClientProvider>);
    expect(await screen.findByText("Priya Shah declined just now.")).toBeInTheDocument();
    expect(screen.getByText(/“Only for finance.” You can ask again./)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Ask for access" })).toBeInTheDocument();
  });

  it("keeps the text when it was not sent", async () => {
    post = { status: 500, body: { detail: "boom" } };
    await write("For Monday.");
    ask();
    expect(await screen.findByRole("alert")).toHaveTextContent("It was not sent. Your text is still here.");
    expect(screen.getByLabelText(/Why do you need access/)).toHaveValue("For Monday.");
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("says when to ask again after the third request of a day", async () => {
    post = { status: 429, body: { detail: "too many" } };
    await write("Please");
    ask();
    expect(await screen.findByText("You asked for this three times today.")).toBeInTheDocument();
    expect(screen.queryByLabelText(/Why do you need access/)).not.toBeInTheDocument();
  });

  it("offers to open it once the owner agreed", async () => {
    cleanup();
    page.body = { ...CLOSED, pending: PENDING };
    render(<QueryClientProvider client={new QueryClient()}><NoAccess type="asset" id="a4" onNavigate={vi.fn()} /></QueryClientProvider>);
    const look = async () => fireEvent.click(await screen.findByRole("button", { name: "Look again" }));
    await look();
    expect(await screen.findByText("Looked just now: no change.")).toBeInTheDocument();
    page.body = { ...CLOSED, has_access: true };
    await look();
    expect(await screen.findByRole("button", { name: "Open it" })).toBeInTheDocument();
  });
});

describe("an item that is not refused", () => {
  it("says that there is no such asset, and where to look", async () => {
    cleanup();
    page = { status: 404, body: { detail: "not found" } };
    render(<QueryClientProvider client={new QueryClient()}><NoAccess type="asset" id="a2" onNavigate={vi.fn()} /></QueryClientProvider>);
    expect(await screen.findByRole("heading", { name: "This asset is not here" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Assets" })).toHaveAttribute("href", expect.stringMatching(/\/assets$/));
    expect(screen.getByRole("link", { name: "Look in Trash" })).toBeInTheDocument();
  });

  it("is not called missing when the check failed", async () => {
    cleanup();
    page = { status: 500, body: {} };
    render(<QueryClientProvider client={new QueryClient()}><NoAccess type="asset" id="a3" onNavigate={vi.fn()} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "This could not be checked" })).toBeInTheDocument());
    expect(screen.queryByRole("heading", { name: /is not here/ })).not.toBeInTheDocument();
  });
});
