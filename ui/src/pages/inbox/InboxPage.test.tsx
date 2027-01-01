import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { inBase, wayOf } from "@/lib/inApp";
import { inboxHandlers } from "@/mocks/handlers/inbox";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { threadHandlers } from "@/mocks/handlers/threads";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { InboxPage } from "./InboxPage";
import { groupOf, wayTo } from "./NotificationsTab";

const API = "/api/v1/portal";
const down = (path: string, status = 500) => http.all(`${API}${path}`, () => HttpResponse.json({ detail: "the database did not answer" }, { status }));

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  act(() => hushToast());
  vi.unstubAllGlobals();
});

function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...inboxHandlers, ...threadHandlers, ...approvalHandlers, ...sharedHandlers);
  renderAt(address, (at) => <><InboxPage {...at} /><Toasts /></>);
  return sent;
}
/** The row about something. */
const card = async (title: RegExp) => (await screen.findAllByRole("heading", { level: 2, name: title }))[0]!.closest("li")!;
const press = (within_: HTMLElement, name: string | RegExp) => fireEvent.click(within(within_).getByRole("button", { name }));
const address = () => window.location.pathname + window.location.search + window.location.hash;

describe("Waiting for you (#3306)", () => {
  it("shows what an approval does before it can be approved, and says it is done in the row", async () => {
    const sent = open("/feedback");
    const row = await card(/Allow 5 more “addSubscribers” calls/);
    await waitFor(() => expect(row).toHaveTextContent("Jennifer Martinez requests your approval."));
    expect(within(row).queryByRole("button", { name: "Approve" })).toBeNull();
    press(row, "Preview");
    expect(await within(row).findByText(/effect of a call cannot be undone/)).toBeInTheDocument();
    press(row, "Approve");
    await within(row).findByRole("status");
    expect(sent.find((r) => r.path.endsWith("/approvals/apr_call_subscribers/approve"))).toBeTruthy();
    // The row stays where it was, and is not asked about again.
    expect(within(row).queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it("offers only to decline a call whose connection is gone", async () => {
    open("/feedback");
    const row = await card(/archiveOrders/);
    press(row, "Preview");
    expect(await within(row).findByText("The connection has been deleted.")).toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: "Approve" })).toBeNull();
    expect(within(row).getByRole("button", { name: "Decline…" })).toBeInTheDocument();
  });

  it("keeps what any administrator may answer in a group of its own, closed and in no number", async () => {
    open("/feedback");
    const own = await screen.findByRole("list", { name: "Waiting for you" });
    const group = await screen.findByRole("region", { name: "Administrator requests" });
    const toggle = within(group).getByRole("button", { name: /^Administrator requests ?\d+$/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(within(group).queryByRole("listitem")).toBeNull();
    const counted = () => Number(/\d+$/.exec(screen.getByRole("tab", { name: /^Waiting for you/ }).textContent!)![0]);
    await waitFor(() => expect(counted()).toBe(within(own).getAllByRole("listitem").length));
    const before = counted();
    fireEvent.click(toggle);
    const row = (await within(group).findByRole("heading", { level: 2, name: "More access to the portal" })).closest("li")!;
    expect(within(own).queryByText("More access to the portal")).toBeNull();
    expect(await card(/Open version 2 of “order-intake”/)).toHaveTextContent("requests approval. Any administrator can decide.");
    // An answer given there stays in its place, and changes no number of the reader's.
    press(row, "Confirm access granted");
    expect(await within(row).findByRole("status")).toHaveTextContent("was notified that access was granted.");
    expect(counted()).toBe(before);
  });

  it("opens the group for a link to one of its rows", async () => {
    Element.prototype.scrollIntoView = vi.fn();
    open("/feedback?open=access_request-ar-5#waiting");
    expect(await screen.findByRole("button", { name: /^Administrator requests/, expanded: true })).toBeInTheDocument();
  });

  it("says that nothing waits when only a group has requests", async () => {
    const queued = { kind: "access_request", id: "ar-9", title: "", asked_by: "kim@example.com", about: { type: "asset", id: "a", title: "Weekly numbers" }, since: "2026-12-26T10:00:00Z", link: "", waits_on: { people: [], why: "queue", queue: "finance, sales" }, record: { id: "ar-9", target_type: "asset", target_id: "a", requester_email: "kim@example.com" } };
    open("/feedback", http.get(`${API}/waiting`, () => HttpResponse.json({ data: [], total: 0, kinds: {}, queues: [{ name: "finance, sales", total: 1, data: [queued] }], unavailable: [] })));
    expect(await screen.findByText("Nothing is waiting for you")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /^Waiting for you/ })).toHaveTextContent(/^Waiting for you$/);
    fireEvent.click(screen.getByRole("button", { name: /^Requests for finance or sales/ }));
    expect(await card(/Weekly numbers/)).toHaveTextContent("requests permission to view this asset. No owner of the asset can answer.");
  });

  it("says why a request waits on the reader", async () => {
    open("/feedback");
    expect(await card(/Put release 41/)).toHaveTextContent("requests your approval. You own this site.");
  });

  it("offers to say why not, keeps what was typed, and says who was first", async () => {
    open("/feedback", http.post(`${API}/access-requests/:id/decline`, () => HttpResponse.json({ detail: "decided", outcome: "approved", decided_by: "lisa.chang@example.com", decided_at: "2026-12-24T10:00:00Z" }, { status: 409 })));
    const row = await card(/Q4 Revenue Dashboard/);
    press(row, "Decline…");
    const why = await within(row).findByRole("textbox");
    await waitFor(() => expect(why).toHaveFocus());
    fireEvent.change(why, { target: { value: "Ask Lisa for the numbers." } });
    press(row, "Decline");
    expect(await within(row).findByText(/Lisa Chang/)).toBeInTheDocument();
    expect(within(row).getByRole("textbox")).toHaveValue("Ask Lisa for the numbers.");
  });

  it("does not decline an approval without a reason", async () => {
    const sent = open("/feedback");
    const row = await card(/Put release 41/);
    press(row, "Preview");
    fireEvent.click(await within(row).findByRole("button", { name: "Decline…" }));
    await within(row).findByRole("textbox");
    press(row, "Decline");
    expect(await within(row).findByText("Enter a reason.")).toBeInTheDocument();
    expect(sent.some((r) => r.path.endsWith("/decline"))).toBe(false);
  });

  it("gives access at once, and takes it back", async () => {
    const sent = open("/feedback");
    const row = await card(/Q4 Revenue Dashboard/);
    await waitFor(() => expect(row).toHaveTextContent(/requests permission to edit your asset/));
    press(row, "Allow editing");
    const said = await within(row).findByRole("status");
    expect(said).toHaveTextContent(/can now edit it and was notified/);
    press(row, "Undo");
    expect(await within(row).findByRole("button", { name: "Allow viewing" })).toBeInTheDocument();
    expect(sent.filter((r) => r.method === "POST").length).toBeGreaterThan(1);
  });

  it("shows one kind at a time", async () => {
    open("/feedback");
    fireEvent.click(await screen.findByRole("button", { name: /^Fixes to confirm/ }));
    const row = await card(/Q4 Performance Review/);
    await waitFor(() => expect(row).toHaveTextContent(/says this is fixed\. Please confirm\./));
    expect(screen.queryByRole("heading", { level: 2, name: /addSubscribers/ })).toBeNull();
  });

  it("brings the row a link names into view", async () => {
    Element.prototype.scrollIntoView = vi.fn();
    open("/feedback?open=access_request-ar-2#waiting");
    await waitFor(() => expect(document.activeElement?.closest("li")?.id).toBe("access_request-ar-2"));
  });

  it("says what could not be looked at, and shows the rest", async () => {
    open("/feedback", http.get(`${API}/waiting`, () => HttpResponse.json({ data: [], total: 0, kinds: {}, unavailable: ["approval"] })));
    expect(await screen.findByText(/Approvals/i)).toBeInTheDocument();
    expect(screen.queryByText("Nothing is waiting for you")).toBeNull();
  });

  it("says when nothing waits, and when it cannot tell", async () => {
    open("/feedback", http.get(`${API}/waiting`, () => HttpResponse.json({ data: [], total: 0, kinds: {}, unavailable: [] })));
    expect(await screen.findByText("Nothing is waiting for you")).toBeInTheDocument();
    cleanup();
    open("/feedback", down("/waiting"));
    expect(await screen.findByText("Requests could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("Your requests are not affected. Try again in a moment.")).toBeInTheDocument();
  });
});

describe("Recent and General (#3307, #3308)", () => {
  it("opens a conversation beside the list, keeps it in the address, and comes back to the list", async () => {
    const sent = open("/feedback?q=Regional#recent");
    fireEvent.click((await screen.findAllByRole("link", { name: /Q3 Regional Review/ }))[0]!);
    const panel = await screen.findByRole("dialog");
    expect(await within(panel).findByRole("link", { name: "Open asset" })).toHaveAttribute("href", expect.stringMatching(/\/assets\/.*#thread-/));
    expect(address()).toMatch(/\?thread=.*q=Regional#recent$/);
    await waitFor(() => expect(sent.some((r) => r.method === "POST" && r.path.endsWith("/read"))).toBe(true));
    press(panel, "Close");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(address()).toMatch(/\/feedback\?q=Regional#recent$/);
  });

  it("opens the conversation an email names, also when it is gone", async () => {
    open("/feedback#thread-thr-nothing");
    expect(await screen.findByText("Conversation not found")).toBeInTheDocument();
  });

  it("narrows to what is new, and says when words find nothing", async () => {
    open("/feedback#recent");
    fireEvent.click(await screen.findByRole("button", { name: /^Unread/ }));
    await waitFor(() => expect(address()).toContain("f.new=yes"));
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "zzz" } });
    expect(await screen.findByText("No conversations match “zzz”.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect((await screen.findAllByRole("link", { name: /Q3 Regional Review/ })).length).toBeGreaterThan(0);
  });

  it("posts, shows the post, and can take it back", async () => {
    const sent = open("/feedback#general");
    fireEvent.click(await screen.findByRole("button", { name: "New post" }));
    const sheet = await screen.findByRole("dialog", { name: "New post" });
    press(sheet, "Post");
    expect(await within(sheet).findByText("Enter a message.")).toBeInTheDocument();
    fireEvent.click(within(sheet).getByRole("radio", { name: /Suggestion/ }));
    fireEvent.change(within(sheet).getByRole("textbox", { name: "Your message" }), { target: { value: "Start with what changed." } });
    press(sheet, "Post");
    await screen.findByText("Posted");
    expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/threads"))?.body).toMatchObject({ kind: "suggestion", body: "Start with what changed.", requires_resolution: false });
    expect(await screen.findByRole("dialog", { name: /General|Conversation/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent.some((r) => r.method === "DELETE")).toBe(true));
  });

  it("keeps the words of a post that did not go out", async () => {
    open("/feedback#general", http.post(`${API}/threads`, () => HttpResponse.json({}, { status: 401 })));
    fireEvent.click(await screen.findByRole("button", { name: "New post" }));
    const sheet = await screen.findByRole("dialog", { name: "New post" });
    const box = within(sheet).getByRole("textbox", { name: "Your message" });
    fireEvent.change(box, { target: { value: "Keep me" } });
    press(sheet, "Post");
    expect(await within(sheet).findByText(/Your session has expired\. Sign in again in another tab, then select Try again\. Your text is kept\./)).toBeInTheDocument();
    expect(box).toHaveValue("Keep me");
  });

  it("is not offered without the Feedback area", async () => {
    useAuthStore.setState((s) => ({ user: s.user && { ...s.user, portal: { feedback: false } } }) as never);
    open("/feedback#recent");
    expect(await screen.findByRole("tab", { name: /Waiting/, selected: true })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Recent" })).toBeNull();
  });
});

describe("a topic of a project (#3597)", () => {
  const row = { id: "tpc-1", kind: "comment", status: "open", must_close: false, about: { type: "project", id: "prj_web", name: "Which slate" }, author_email: "lisa.chang@example.com", excerpt: "The dark one?", answers: 2, created_at: "2026-12-30T10:00:00Z", last_at: "2026-12-30T11:00:00Z", new: true };
  const event = { id: "e1", thread_id: "tpc-1", event_type: "comment", author_id: "l", author_email: "lisa.chang@example.com", body: "The dark one?", created_at: "2026-12-30T10:00:00Z" };
  const answering = (status: string) => [
    http.get(`${API}/threads/list`, () => HttpResponse.json({ items: [{ ...row, status }], total: 1, all: 1, page: 1, per_page: 50, filters: {} })),
    http.get(`${API}/threads/tpc-1/conversation`, () => HttpResponse.json({ ...row, status, events: [event] })),
    http.get(`${API}/threads/tpc-1/events`, () => HttpResponse.json({ data: [event], total: 1 })),
    http.get(`${API}/threads/tpc-1`, () => HttpResponse.json({ id: "tpc-1", kind: "comment", target_type: "project", project_id: "prj_web", title: "Which slate", author_id: "l", author_email: "lisa.chang@example.com", status, visibility: "internal", requires_resolution: false, validation_state: "none", created_at: row.created_at, updated_at: row.last_at, permissions: { change_status: false } })),
  ];

  it("is a row that says so, opens beside the list, and is answered there", async () => {
    const sent = open("/feedback#recent", ...answering("open"));
    const item = (await screen.findByText("Which slate")).closest("li")!;
    await waitFor(() => expect(item).toHaveTextContent("Topic by Lisa Chang"));
    expect(item).toHaveTextContent("2 answers");
    fireEvent.click(within(item).getByRole("link", { name: /Which slate/ }));
    const panel = await screen.findByRole("dialog");
    expect(await within(panel).findByRole("link", { name: "Open topic" })).toHaveAttribute("href", inBase("/projects/prj_web/discussions/tpc-1"));
    expect(await within(panel).findByRole("textbox")).toBeInTheDocument();
    // An administrator is offered nothing that a topic refuses.
    expect(within(panel).queryByRole("button", { name: "More actions for this thread" })).toBeNull();
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/threads/tpc-1/read"))).toBe(true));
  });

  it("that is closed is read, and offers no reply", async () => {
    open("/feedback#recent", ...answering("resolved"));
    const item = (await screen.findByText("Which slate")).closest("li")!;
    expect(item).toHaveTextContent("Closed");
    fireEvent.click(within(item).getByRole("link", { name: /Which slate/ }));
    const panel = await screen.findByRole("dialog");
    expect(await within(panel).findByText(/The topic is closed/)).toBeInTheDocument();
    await within(panel).findByText("The dark one?");
    expect(within(panel).queryByRole("textbox")).toBeNull();
  });
});

describe("Notifications (#3309)", () => {
  it("opens what a notification is about and marks it as read", async () => {
    const sent = open("/feedback#notifications");
    fireEvent.click(await screen.findByRole("link", { name: /“Daily sales report” failed/ }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/notifications/read"))).toBe(true));
  });

  it("leaves a read one in the list of what is not read, and undoes marking all", async () => {
    const sent = open("/feedback?f.unread=yes#notifications");
    const row = (await screen.findByRole("link", { name: /David Park mentioned you/ })).closest("li")!;
    press(row, "Mark as read");
    expect(await within(row).findByRole("button", { name: "Mark as unread" })).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("button", { name: /^Mark all \d+ as read$/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    await screen.findByText("Marked as unread");
    expect(sent.some((r) => r.path.includes("undo"))).toBe(true);
  });

  it("puts a notification back when it was not marked", async () => {
    open("/feedback#notifications", down("/notifications/read"));
    const row = (await screen.findByRole("link", { name: /Your request was approved/ })).closest("li")!;
    press(row, "Mark as read");
    expect(await within(row).findByText("The notification could not be updated. Try again.")).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Mark as read" })).toBeInTheDocument();
  });

  it("leads only to pages of the portal and web addresses", () => {
    expect(wayOf("javascript:alert(1)")).toEqual({});
    expect(wayOf("https://shop.example.com/a")).toMatchObject({ host: "shop.example.com" });
    expect(wayOf("/portal/assets/a-1").path).toBeTruthy();
    expect(wayOf(undefined)).toEqual({});
  });

  it("leads to the item that was shared, not to its shared page", () => {
    const link = `${window.location.origin}/portal/view/2f1c`;
    const shared = { category: "share", item_id: "a 1", link };
    expect(wayTo({ ...shared, kind: "asset" })).toEqual({ path: "/assets/a%201", href: inBase("/assets/a%201") });
    expect(wayTo({ ...shared, kind: "collection" }).path).toBe("/collections/a%201");
    // A prompt's link is its own page, and a link posted to a channel may be all its reader has.
    expect(wayTo({ ...shared, kind: "prompt", link: "/portal/prompts/p-1" }).path).toBe("/prompts/p-1");
    expect(wayTo({ ...shared, kind: "asset", category: "channel" }).path).toBe("/view/2f1c");
  });

  it("leads to an address of this host outside the portal in a new tab", () => {
    expect(wayOf(`${window.location.origin}/api/v1/reports/1`)).toMatchObject({ host: window.location.host });
  });

  it("puts each day under its heading", () => {
    const now = new Date(2026, 11, 24, 9);
    expect(groupOf(new Date(2026, 11, 24, 1).toISOString(), now)).toBe("Today");
    expect(groupOf(new Date(2026, 11, 23, 23).toISOString(), now)).toBe("Yesterday");
    expect(groupOf(new Date(2026, 11, 19).toISOString(), now)).toBe("Last 7 days");
    expect(groupOf(new Date(2026, 11, 2).toISOString(), now)).toBe("Earlier");
  });
});
