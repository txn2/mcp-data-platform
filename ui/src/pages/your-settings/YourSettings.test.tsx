import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockResetPeople } from "@/mocks/data/accessPeople";
import { mockOwn, mockResetOwn } from "@/mocks/data/ownSettings";
import { handlers } from "@/mocks/handlers";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { renderWithQuery, serve } from "@/test/serve";
import { YourSettingsPage } from "./YourSettingsPage";

const API = "/api/v1/portal";
const broken = () => HttpResponse.json({ detail: "the connection was lost" }, { status: 500 });
const writeText = vi.fn(async (_text: string) => {});

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
});
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  mockResetOwn();
  mockResetPeople();
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 1024 });
});

const onNavigate = vi.fn();
function open(...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderWithQuery(<YourSettingsPage onNavigate={onNavigate} />);
  return sent;
}
const radio = (name: string) => screen.findByRole("radio", { name });
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const writes = (sent: ReturnType<typeof serve>, end: string) => sent.filter((r) => r.method !== "GET" && r.path.endsWith(end));

describe("emails", () => {
  it("saves one choice at once and says so beside it", async () => {
    let answer = () => {};
    const sent = open(http.put(`${API}/notification-prefs`, () => new Promise<undefined>((done) => { answer = () => done(undefined); })));
    fireEvent.click(await radio("Shares: No email"));
    expect(await radio("Shares: No email")).toBeChecked();
    expect(within(screen.getByRole("row", { name: /^Shares/ })).getByText("Saving…")).toBeInTheDocument();
    await waitFor(() => expect(writes(sent, "/notification-prefs")).toHaveLength(1));
    answer();
    expect(await within(screen.getByRole("row", { name: /^Shares/ })).findByText("Saved")).toBeInTheDocument();
    expect(writes(sent, "/notification-prefs").map((r) => r.body)).toEqual([{ categories: { share: "off" } }]);
  });

  it("puts the saved choice back when it was not saved, and says what it is", async () => {
    open(http.put(`${API}/notification-prefs`, broken));
    fireEvent.click(await radio("Mentions: Daily summary"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Not saved. It is still “Immediately”.");
    expect(await radio("Mentions: Immediately")).toBeChecked();
  });

  it("keeps the newer of two choices made in a row", async () => {
    const sent = open();
    fireEvent.click(await radio("Mentions: Daily summary"));
    fireEvent.click(await radio("Mentions: No email"));
    await screen.findByText("Saved");
    expect(await radio("Mentions: No email")).toBeChecked();
    expect(writes(sent, "/notification-prefs").map((r) => r.body)).toEqual([{ categories: { mention: "daily" } }, { categories: { mention: "off" } }]);
    expect(mockOwn.prefs.categories.mention).toBe("off");
  });

  it("changes all of them in one request, and brings the choices before back", async () => {
    const sent = open();
    const before = { ...mockOwn.prefs.categories };
    expect(await screen.findByText("The settings below differ.")).toBeInTheDocument();
    fireEvent.click(await radio("All notifications: Daily summary"));
    await waitFor(() => expect(useToastState.getState().shown?.text).toBe("All notifications: daily summary"));
    expect(writes(sent, "/notification-prefs")).toHaveLength(1);
    expect(new Set(Object.values(mockOwn.prefs.categories))).toEqual(new Set(["daily"]));
    expect(screen.queryByText("The settings below differ.")).not.toBeInTheDocument();

    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(mockOwn.prefs.categories).toEqual(before));
    expect(await radio("Shares: Daily summary")).toBeChecked();
  });

  it("says when the daily email comes, and that Account cannot be turned off", async () => {
    mockOwn.prefs.daily_at = new Date(2026, 11, 25, 8, 0).toISOString();
    open();
    expect(await screen.findByRole("columnheader", { name: /Daily summary/ })).toHaveTextContent("at 8:00 AM");
    expect(screen.getByRole("row", { name: /^Account/ })).toHaveTextContent("Always immediately");
    expect(screen.queryByRole("radio", { name: /^Account/ })).not.toBeInTheDocument();
  });

  it("is a list with one choice for each kind on a phone", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    open();
    expect(await screen.findByRole("combobox", { name: "All notifications" })).toHaveTextContent("Mixed");
    expect(screen.getByRole("combobox", { name: "Shares" })).toHaveTextContent("Daily summary");
    expect(screen.queryByRole("radio", { name: /^Shares/ })).not.toBeInTheDocument();
  });

  it("says that no email can be sent, and sends an administrator to where it is set up", async () => {
    mockOwn.prefs.delivery_available = false;
    open();
    expect(await screen.findByText("Email is not set up yet.")).toBeInTheDocument();
    expect(await radio("Shares: Immediately")).toBeDisabled();
    await press("Set up email");
    expect(onNavigate).toHaveBeenCalledWith("/admin/settings/email");
  });

  it("tells everyone else whom to ask", async () => {
    signIn("sarah.chen@example.com", false);
    mockOwn.prefs.delivery_available = false;
    open();
    expect(await screen.findByText(/An administrator has to set up a mail server/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Set up email" })).not.toBeInTheDocument();
  });
});

describe("addresses", () => {
  it("saves where emails go at once", async () => {
    const sent = open();
    fireEvent.click(await screen.findByRole("radio", { name: /^s\.chen@example\.org/ }));
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    expect(writes(sent, "/me/notify-to").map((r) => r.body)).toEqual([{ address: "s.chen@example.org" }]);
    expect(screen.getByRole("radio", { name: /^s\.chen@example\.org/ })).toBeChecked();
  });

  it("goes back to the saved one when it was not saved", async () => {
    open(http.put(`${API}/me/notify-to`, broken));
    fireEvent.click(await screen.findByRole("radio", { name: /^s\.chen@example\.org/ }));
    expect(await screen.findByText(/It is still “sarah\.chen@example\.com”/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("radio", { name: /^sarah\.chen@example\.com/ })).toBeChecked());
  });

  it("fails by itself and is loaded again", async () => {
    let fails = true;
    open(http.get(`${API}/me/account`, () => (fails ? broken() : undefined)));
    expect(await screen.findByText("These settings could not be loaded")).toBeInTheDocument();
    expect(await radio("Shares: Daily summary")).toBeChecked();
    fails = false;
    await press("Try again");
    expect(await screen.findByRole("radio", { name: /^sarah\.chen@example\.com/ })).toBeChecked();
  });
});

describe("API keys", () => {
  const row = async (name: string) => (await screen.findByText(name)).closest("li")!;

  it("says how each key was made and used, and when it ends", async () => {
    open();
    expect(await row("Spreadsheet on my laptop")).toHaveTextContent(/Created on .+\. Last used 2 hours ago\. No expiration/);
    expect(await row("Nightly copy to the archive")).toHaveTextContent(/Created for you by an administrator on .+Permissions were set by an administrator\. Role: archive/);
    expect(await row("Old test")).toHaveTextContent(/Not used since .+\. Expired on/);
    const file = await row("Backup of the project files");
    expect(file).toHaveTextContent("Set in the configuration file.");
    expect(within(file).queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByText("Q")).not.toBeInTheDocument();
    await press("Show all 9");
    expect(await row("Q")).toHaveTextContent("Never used.");
  });

  it("makes a key for 90 days, and shows it once", async () => {
    const sent = open();
    await press("New API key…");
    const sheet = await screen.findByRole("dialog", { name: "New API key" });
    fireEvent.click(within(sheet).getByRole("button", { name: "Create key" }));
    expect(await within(sheet).findByText("Enter a name.")).toBeInTheDocument();
    fireEvent.change(within(sheet).getByLabelText(/^Name/), { target: { value: "Planning sheet" } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Create key" }));

    const once = await screen.findByRole("dialog", { name: "Your new API key" });
    expect(writes(sent, "/api-keys").map((r) => r.body)).toEqual([{ name: "Planning sheet", expires_in: "2160h" }]);
    fireEvent.click(within(once).getByRole("button", { name: "Copy Key" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(expect.stringMatching(/^example0000/)));
    await within(once).findByRole("button", { name: "Copied: Key" });
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    await waitFor(() => expect(document.body.textContent).not.toContain("example0000"));
    expect(await row("Planning sheet")).toHaveTextContent("Never used.");
  });

  it("says in the field that a name is taken, and what a name cannot have", async () => {
    open();
    await press("New API key…");
    const name = await screen.findByLabelText(/^Name/);
    fireEvent.change(name, { target: { value: "a/b" } });
    fireEvent.click(screen.getByRole("button", { name: "Create key" }));
    expect(await screen.findByText("A name cannot have : / or \\.")).toBeInTheDocument();
    fireEvent.change(name, { target: { value: "old test" } });
    fireEvent.click(screen.getByRole("button", { name: "Create key" }));
    expect(await screen.findByText("You already have a key with this name. Choose another name.")).toBeInTheDocument();
    expect(name).toHaveValue("old test");
  });

  it("says what stops when a key is revoked, and that it is done", async () => {
    const sent = open();
    await press("Revoke Nightly copy to the archive");
    const ask = await screen.findByRole("dialog", { name: "Revoke the key “Nightly copy to the archive”?" });
    expect(ask).toHaveTextContent("Programs that use this key lose access immediately. It was last used yesterday. This cannot be undone.");
    fireEvent.click(within(ask).getByRole("button", { name: "Revoke key" }));
    await waitFor(() => expect(screen.queryByText("Nightly copy to the archive")).not.toBeInTheDocument());
    expect(writes(sent, "/api-keys/Nightly%20copy%20to%20the%20archive")).toHaveLength(1);
    expect(useToastState.getState().shown?.text).toBe("“Nightly copy to the archive” is revoked");
  });

  it("shows first a key that has to be confirmed, and makes it work once the person says it is theirs", async () => {
    const sent = open();
    const mine = await row("Old laptop");
    expect(mine).toHaveTextContent("Confirm this key to activate it.It was created before your address was verified. Confirm it only if you created it. Otherwise, delete it.");
    expect(within(mine).getByRole("button", { name: "Delete Old laptop" })).toBeInTheDocument();
    fireEvent.click(within(mine).getByRole("button", { name: "Confirm Old laptop" }));
    const ask = await screen.findByRole("dialog", { name: "Confirm the key “Old laptop”?" });
    expect(writes(sent, "/confirm")).toHaveLength(0);
    fireEvent.click(within(ask).getByRole("button", { name: "Confirm key" }));
    await waitFor(() => expect(useToastState.getState().shown?.text).toBe("The key “Old laptop” is active"));
    expect(writes(sent, "/api-keys/Old%20laptop/confirm")).toHaveLength(1);
    await waitFor(() => expect(screen.queryByText(/Confirm this key to activate it\./)).toBeNull());
  });

  it("keeps the question open when it was not revoked", async () => {
    open(http.delete(`${API}/api-keys/:name`, broken));
    await press("Remove Old test");
    const ask = await screen.findByRole("dialog");
    expect(ask).toHaveTextContent("This key no longer works. It is removed from this list.");
    fireEvent.click(within(ask).getByRole("button", { name: "Remove" }));
    expect(await within(ask).findByText(/the connection was lost/)).toBeInTheDocument();
  });

  it("makes no more than 25", async () => {
    mockOwn.keys = Array.from({ length: 25 }, (_, i) => ({ name: `Report ${i + 1}`, roles: [], set_in: "portal" as const }));
    open();
    expect(await screen.findByText(/keys, which is the limit\. Revoke a key to create another\./)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /New API key/ }));
    expect(screen.queryByRole("dialog", { name: "New API key" })).not.toBeInTheDocument();
  });

  it("says why there are none to someone signed in with a key, and where none can be stored", async () => {
    const answer = (status: number) => http.get(`${API}/api-keys`, () => HttpResponse.json({ error: "no" }, { status }));
    open(answer(403));
    expect(await screen.findByText("You are signed in with an API key")).toBeInTheDocument();
    cleanup();
    open(answer(404));
    expect(await screen.findByText(/API keys are not available in this portal\. Contact an administrator\./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New API key/ })).not.toBeInTheDocument();
  });

  it("is not there for a person from outside", async () => {
    useAuthStore.setState((s) => ({ user: { ...s.user!, portal: { external: true } } }));
    const sent = open();
    await radio("Shares: Daily summary");
    expect(screen.queryByText("API keys")).not.toBeInTheDocument();
    expect(sent.some((r) => r.path.endsWith("/api-keys"))).toBe(false);
  });
});
