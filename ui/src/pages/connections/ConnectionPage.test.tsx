import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { findMockConnection } from "@/mocks/data/connectionStore";
import { chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { callsThatFit, pathProblem } from "./AddReadOperation";
import { withHealth } from "./health";
import { lostOf } from "./signIn";
import { open, startWithMocks } from "./testConnections";
import { alsoOf, toneOf } from "./words";

startWithMocks();

const card = async (title: RegExp | string) => (await screen.findByRole("heading", { name: title })).closest("[data-slot=card]") as HTMLElement;

describe("whether a connection works", () => {
  it("says which part is wrong, what the other side said, and what to do", async () => {
    open("/api/maps");
    expect(await screen.findByText(/responds but rejects the credentials/)).toBeInTheDocument();
    await press("Test");
    await waitFor(() => expect(said()).toBe("“maps” responded but rejected the key or password"));
    await press("Edit key or password");
    expect(window.location.pathname).toMatch(/\/admin\/connections\/api\/maps\/edit$/);
    expect(window.location.hash).toBe("#sign-in");
  });

  it("leads to the value that is missing", async () => {
    open("/api/acme-shipping", http.get("/api/v1/admin/connection-instances/:kind/:name/state", () => HttpResponse.json({ ...listed("api", "shop"), state: "waiting", waiting_for: ["SHOP_KEY"], problems: [{ state: "waiting" }] })));
    await press("Enter value of SHOP_KEY");
    expect(window.location.pathname).toMatch(/\/admin\/secrets\/SHOP_KEY$/);
  });

  it("says when it is gone, and leads back", async () => {
    open("/api/no-such");
    expect(await screen.findByText(/It was deleted, or the link is incorrect/)).toBeInTheDocument();
  });

  it("is gone after it is deleted", async () => {
    open("/api/courier");
    await screen.findByRole("heading", { name: "courier" });
    await chooseIn(/^More/, "Delete…");
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/Its settings and secrets were deleted/)).toBeInTheDocument();
  });

  it("lists what uses it, and finds one in a long list", async () => {
    open("/api/shop");
    const used = await card(/^Used by/);
    expect(await within(used).findByText("Weekly returns")).toBeInTheDocument();
    expect(within(used).getByText(/2 prompts of other people/)).toBeInTheDocument();
    fireEvent.change(within(used).getByRole("textbox", { name: "Search uses" }), { target: { value: "refund a" } });
    expect(within(used).getByText("Refund a customer")).toBeInTheDocument();
    expect(within(used).queryByText("Weekly returns")).toBeNull();
  });
});

const listed = (kind: string, name: string) => {
  const { config: _config, answers: _answers, ...c } = findMockConnection(kind, name)!;
  return { ...c, state: "works", needs_attention: false, place: null };
};

describe("what a real server leaves out", () => {
  it("shows the settings of a connection that has none", async () => {
    open("/api/maps/settings", http.get("/api/v1/admin/connection-instances/effective", () => HttpResponse.json([{ kind: "api", name: "maps", connection: "maps" }])));
    expect(await screen.findByRole("heading", { name: "Settings" })).toBeInTheDocument();
    expect(screen.queryByText("Something went wrong")).toBeNull();
  });

  it("does not ask to sign in again where nobody ever did", () => {
    const down = { ...listed("mcp", "chat"), waiting_for: [], state: "down" as const, problems: [{ state: "down" as const }, { state: "sign_in" as const, reason: "never" }] };
    expect(alsoOf(down)).toBe("not signed in yet");
  });

  it("names no service where none is known", async () => {
    open("/mcp/chat/sign-in", http.get("/api/v1/admin/connections/:kind/:name/oauth-status", () => HttpResponse.json({ state: "never" })), http.get("/api/v1/admin/connection-instances/:kind/:name/state", () => HttpResponse.json({ ...listed("mcp", "chat"), sign_in: { state: "never" }, state: "sign_in", problems: [{ state: "sign_in", reason: "never" }] })));
    expect((await screen.findByText(/^Sign in once at/)).textContent).toMatch(/^Sign in once at the service\./);
  });
});

describe("a database that needs attention", () => {
  it("says so, and leads to what was found", async () => {
    open("/appdb/acme-shop");
    expect(await screen.findByRole("heading", { name: "Working, needs attention" })).toBeInTheDocument();
    expect(screen.getByText("Needs attention")).toBeInTheDocument();
    await press("Open Health");
    expect(window.location.pathname).toMatch(/\/admin\/connections\/appdb\/acme-shop\/health$/);
  });

  it("takes the newer of the two checks", () => {
    const { config: _config, answers: _answers, ...c } = findMockConnection("appdb", "acme-shop")!;
    const now = { ...c, state: "trouble" as const, needs_attention: true, waiting_for: [] };
    const [older, newer] = ["2020-01-01T00:00:00Z", new Date().toISOString()];
    expect(toneOf(now)).toBe("bad");
    expect(withHealth(now, { status: "healthy", generated_at: older })).toBe(now);
    expect(withHealth(now, { status: "healthy", generated_at: newer }).state).toBe("works");
    const warned = withHealth({ ...now, problems: [{ state: "waiting" }], state: "waiting" }, { status: "warning", generated_at: newer });
    expect([warned.state, alsoOf(warned)]).toEqual(["waiting", "needs attention"]);
    expect(toneOf(withHealth(now, { status: "warning", generated_at: newer }))).toBe("warn");
  });
});

describe("what is known about it", () => {
  it("stands beside the overview, with the description, and nowhere else", async () => {
    open("/api/shop");
    const about = await card("About");
    expect(within(about).getByText(findMockConnection("api", "shop")!.description!)).toBeInTheDocument();
    expect(await within(about).findByText("API description")).toBeInTheDocument();
    for (const [tab, title] of [["Sign-in", "Client registration"], ["Settings", "Settings"], ["Handlers", "Policies"]] as const) {
      fireEvent.mouseDown(screen.getByRole("tab", { name: tab }));
      fireEvent.mouseUp(screen.getByRole("tab", { name: tab }));
      expect(await screen.findByRole("heading", { name: new RegExp(`^${title}`) })).toBeInTheDocument();
      expect(screen.queryByRole("heading", { name: "About" })).toBeNull();
      expect(screen.queryByText(findMockConnection("api", "shop")!.description!)).toBeNull();
    }
  });
});

describe("the sign-in", () => {
  it("goes to the page of the service, and nowhere else", async () => {
    const sent = open("/mcp/chat/sign-in", http.post("/api/v1/admin/connections/:kind/:name/oauth-start", () => HttpResponse.json({ authorization_url: "https://login.chat.example.com/authorize?x=1" })));
    expect((await screen.findAllByText("Not signed in yet")).length).toBeGreaterThan(0);
    const assign = vi.fn();
    const { pathname, search, hash, origin, href } = window.location;
    const before = Object.getOwnPropertyDescriptor(window, "location")!;
    Object.defineProperty(window, "location", { configurable: true, value: { pathname, search, hash, origin, href, assign } });
    onTestFinished(() => { Object.defineProperty(window, "location", before); });
    await press("Sign in");
    await waitFor(() => expect(assign).toHaveBeenCalledWith("https://login.chat.example.com/authorize?x=1"));
    expect(sentTo(sent, "POST", /oauth-start/)[0]?.body).toMatchObject({ return_url: expect.stringMatching(/\/admin\/connections\/mcp\/chat\/sign-in$/) });
  });

  it("runs in the browser when the page is in Plexara Desktop, and shows how it ended by itself (#3720)", async () => {
    window.plexaraDesktop = { version: 1, renewSession: async () => true, signIn: vi.fn(), setUnread: vi.fn(), notify: vi.fn(), onOpen: vi.fn() };
    onTestFinished(() => { delete window.plexaraDesktop; });
    const sent = open("/mcp/chat/sign-in", http.post("/api/v1/admin/connections/:kind/:name/oauth-start", () => HttpResponse.json({ authorization_url: "https://login.chat.example.com/authorize?x=1" })));
    await screen.findAllByText("Not signed in yet");
    const assign = vi.fn();
    const { pathname, search, hash, origin, href } = window.location;
    const before = Object.getOwnPropertyDescriptor(window, "location")!;
    Object.defineProperty(window, "location", { configurable: true, value: { pathname, search, hash, origin, href, assign } });
    onTestFinished(() => { Object.defineProperty(window, "location", before); });
    await press("Sign in");
    await waitFor(() => expect(assign).toHaveBeenCalledWith("https://login.chat.example.com/authorize?x=1"));
    expect(sentTo(sent, "POST", /oauth-start/)[0]?.body).toMatchObject({ own_window: true });
    expect(await screen.findByRole("button", { name: "Sign in" })).toBeEnabled();
    Object.assign(findMockConnection("mcp", "chat")!, { problems: [], sign_in: { state: "ok", at: new Date().toISOString(), renews: true } });
    await waitFor(() => expect(screen.queryByText("Not signed in yet")).toBeNull(), { timeout: 6_000 });
  }, 15_000);

  it("does not follow an address that is not a web address", async () => {
    open("/api/shop-test/sign-in", http.post("/api/v1/admin/connections/:kind/:name/oauth-start", () => HttpResponse.json({ authorization_url: "javascript:alert(1)" })));
    await press("Sign in again");
    expect(await screen.findByText("The sign-in URL in the settings is not valid.")).toBeInTheDocument();
  });

  it("says once that it worked, and takes that out of the address", async () => {
    open("/api/shop/sign-in?signed_in=1");
    await waitFor(() => expect(said()).toBe("Signed in to “shop”."));
    expect(window.location.search).toBe("");
  });

  it("starts again with what the page of the service gave back", async () => {
    const sent = open("/api/shop-test/sign-in?sign_in_again=abc", http.post("/api/v1/admin/connections/:kind/:name/oauth-start", () => HttpResponse.json({ detail: "This link was used already." }, { status: 404 })));
    expect(await screen.findByText("This link was used already.")).toBeInTheDocument();
    expect(sentTo(sent, "POST", /oauth-start/).map((s) => s.body)).toEqual([{ again: "abc" }]);
  });

  it("says why it ended and what happened, in words", async () => {
    open("/api/shop-test/sign-in");
    expect(await screen.findByText(/rejected the renewal/)).toBeInTheDocument();
    expect(await screen.findByText("Ended by the sign-in service")).toBeInTheDocument();
    expect(screen.queryByText(/refresh_failed_revoked/)).toBeNull();
  });

  it("keeps the last state when a renewal does not work", async () => {
    open("/api/invoices/sign-in");
    await press("Renew now");
    expect(await screen.findByText("The sign-in could not be renewed.")).toBeInTheDocument();
  });

  it("asks before the portal registers again, which ends the sign-in", async () => {
    open("/mcp/calendar/sign-in");
    await press("Register again…");
    expect(await screen.findByText(/calls fail until someone signs in again/)).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Register again" }));
    await waitFor(() => expect(said()).toBe("The portal was registered. Sign in now."));
  });

  it("knows why the service does not know the portal", () => {
    expect(lostOf(undefined, true)).toBe("");
    expect(lostOf({ method: "registered", needs_registration: true }, true)).toBe("none");
    expect(lostOf({ method: "registered", client_id: "c", needs_registration: true }, false)).toBe("gone");
    expect(lostOf({ method: "registered", client_id: "c", secret_expires_at: "2020-01-01T00:00:00Z" }, false)).toBe("secret");
  });
});

describe("the settings", () => {
  it("shows no secret, and takes out old settings with a way back", async () => {
    const sent = open("/api/shop/settings");
    expect(await screen.findByText("Set, hidden")).toBeInTheDocument();
    expect(screen.queryByText("[REDACTED]")).toBeNull();
    await press("Remove them");
    await waitFor(() => expect(said()).toBe("The unused settings were removed"));
    await waitFor(() => expect(screen.queryByText(/unused settings are still stored/)).toBeNull());
    undo();
    await waitFor(() => expect(sentTo(sent, "PUT", /api\/shop$/)).toHaveLength(1));
  });

  it("has the attributes of the connection", async () => {
    open("/trino/acme-warehouse/settings");
    expect(await within(await screen.findByTestId("attributes-card")).findByText("Review")).toBeInTheDocument();
  });
});

describe("the operations of an API", () => {
  it("takes one back, and puts it back on Undo", async () => {
    const sent = open("/api/shop/operations");
    const list = await screen.findByRole("list", { name: "Read-only operations" });
    fireEvent.click(within(list).getAllByRole("button", { name: /^Remove/ })[0]!);
    await waitFor(() => expect(said()).toMatch(/^The operation was removed/));
    expect(sentTo(sent, "DELETE", /read-operations/)).toHaveLength(1);
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /read-operations/)[0]?.body).toEqual({ method: "POST", path: "/orders/search" }));
  });

  it("adds one by its path when there is no description, and says which calls fit", async () => {
    const paths = { items: [{ method: "POST", path: "/reports/7/search", calls: 12, described: false, marked: false }], more: false, marks: [] };
    open("/api/courier/operations", http.get("/api/v1/admin/connections/:kind/:name/calls/paths", () => HttpResponse.json(paths)));
    await press("Add operation");
    await type(/^Path/, "reports");
    expect(await screen.findByText(/Enter a path that starts with/)).toBeInTheDocument();
    await type(/^Path/, "/reports/{id}/search");
    expect(await screen.findByText("Matches 12 calls of the last 30 days.")).toBeInTheDocument();
    await press("Add");
    await waitFor(() => expect(said()).toBe("The operation was added"));
  });

  it("knows a path and the calls that it stands for", () => {
    expect(["/a/{id}", "/a.b/c"].map(pathProblem)).toEqual(["", ""]);
    expect(["a", "/a?x=1", "/a b", "/a/{", "/a/{}"].map((p) => pathProblem(p) !== "")).toEqual([true, true, true, true, true]);
    const paths = { items: [{ method: "POST", path: "/a.b/7", calls: 3, described: false, marked: false }, { method: "POST", path: "/aXb/7", calls: 5, described: false, marked: false }, { method: "POST", path: "/a.b/7/c", calls: 9, described: false, marked: false }], more: false, marks: [] };
    expect(callsThatFit(paths, { method: "POST", path: "/a.b/{id}" })).toBe(3);
    expect(callsThatFit(paths, { method: "PUT", path: "/a.b/{id}" })).toBe(0);
  });
});
