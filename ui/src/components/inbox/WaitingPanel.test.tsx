import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, screen, fireEvent, cleanup, within, waitFor } from "@testing-library/react";
import type { WaitingEntry, WaitingResult } from "@/api/portal/hooks/waiting";

// Each mutation hook hands back the mutate it was given, so a test drives
// the server's answer through onSuccess or onError.
const h = vi.hoisted(() => {
  const mutation = () => ({ mutate: vi.fn(), isPending: false, error: null as unknown });
  return {
    waiting: { data: undefined as WaitingResult | undefined, isLoading: false, error: null as unknown, refetch: vi.fn() },
    decideApproval: mutation(),
    decideAccess: mutation(),
    markRead: mutation(),
    append: mutation(),
    askValidation: mutation(),
    respond: mutation(),
    update: mutation(),
    apiFetch: vi.fn(),
  };
});

vi.mock("@/api/portal/hooks/waiting", () => ({ useWaiting: () => h.waiting }));
vi.mock("@/api/portal/hooks/approvals", () => ({ useDecideApproval: () => h.decideApproval }));
vi.mock("@/api/portal/hooks/accessRequests", () => ({ useDecideAccessRequest: () => h.decideAccess }));
vi.mock("@/api/portal/hooks/notifications", () => ({ useMarkNotificationsRead: () => h.markRead }));
vi.mock("@/api/portal/hooks/threads", () => ({
  useAppendThreadEvent: () => h.append,
  useRequestValidation: () => h.askValidation,
  useRespondValidation: () => h.respond,
  useUpdateThread: () => h.update,
}));
vi.mock("@/api/portal/client", () => ({ apiFetch: h.apiFetch }));
vi.mock("@/components/feedback/SignoffBadge", async (orig) => ({
  ...(await orig<typeof import("@/components/feedback/SignoffBadge")>()),
  SignoffBadge: ({ id }: { id: string }) => <span>signoff {id}</span>,
}));

import { WaitingPanel, merged } from "./WaitingPanel";
import { useAuthStore } from "@/stores/auth";

const NOW = new Date().toISOString();
const onOpenThread = vi.fn();
const onNavigate = vi.fn();

function entry(over: Partial<WaitingEntry>): WaitingEntry {
  return { kind: "feedback", id: "x", title: "T", since: NOW, link: "/portal/feedback", record: {}, ...over };
}

const approval = entry({
  kind: "approval",
  id: "apr_1",
  title: "Publish order-intake version 3",
  link: "/portal/approvals/apr_1",
  record: { id: "apr_1", requester_email: "sam@example.com", approvers: ["finance"], status: "pending", reason: "" },
});
const access = entry({
  kind: "access_request",
  id: "ar_1",
  title: "Dana asked to open Q3 forecast",
  about: { type: "asset", id: "a1", title: "Q3 forecast" },
  record: {
    id: "ar_1",
    target_type: "asset",
    target_id: "a1",
    requester_email: "dana@example.com",
    owner_email: "me@example.com",
    message: "For the board deck",
    target_name: "Q3 forecast",
  },
});
const feedback = entry({
  kind: "feedback",
  id: "t1",
  title: "Totals are off",
  about: { type: "asset", id: "a1", title: "Q3 forecast" },
  link: "/portal/assets/a1",
  record: {
    id: "t1",
    author_email: "ann@example.com",
    status: "open",
    target_type: "asset",
    event_count: 3,
    first_message: "The March total double counts refunds.",
  },
});
const mention = entry({
  kind: "mention",
  id: "41",
  title: "ann@example.com mentioned you",
  record: { id: 41, item_id: "t9", item_title: "Pricing page", actor: "ann@example.com", excerpt: "@me can you look?" },
});
const validation = entry({
  kind: "validation",
  id: "t2",
  title: "Broken link",
  about: { type: "collection", id: "c1", title: "Onboarding" },
  record: { id: "t2", status: "resolved" },
});
const insight = entry({ kind: "insight", id: "in_1", title: "Refunds are net", asked_by: "lee@example.com", link: "/portal/knowledge#insights" });

function show(data: WaitingEntry[], over: Partial<WaitingResult> = {}) {
  h.waiting.data = { data, total: data.length, unavailable: [], limit: 50, offset: 0, ...over };
  render(<WaitingPanel onOpenThread={onOpenThread} onNavigate={onNavigate} />);
}

/** answer calls the success handler the last mutate was given. */
function answer(m: { mutate: ReturnType<typeof vi.fn> }, value?: unknown) {
  const opts = m.mutate.mock.lastCall?.[1] as { onSuccess?: (v: unknown) => void };
  act(() => opts.onSuccess?.(value));
}

function refuse(m: { mutate: ReturnType<typeof vi.fn> }, err: unknown) {
  const opts = m.mutate.mock.lastCall?.[1] as { onError?: (e: unknown) => void };
  act(() => opts.onError?.(err));
}

const row = (kind: string, id: string) => screen.getByTestId(`waiting-${kind}-${id}`);

beforeEach(() => {
  vi.clearAllMocks();
  h.waiting.isLoading = false;
  h.waiting.error = null;
  for (const m of [h.decideApproval, h.decideAccess, h.markRead, h.append, h.askValidation, h.respond, h.update]) m.error = null;
  useAuthStore.setState({ user: { user_id: "u", email: "me@example.com", persona: "finance", roles: [], is_admin: false } as never });
});

afterEach(cleanup);

describe("WaitingPanel (#2907)", () => {
  it("says nothing is waiting, and what would appear", () => {
    show([]);
    expect(screen.getByText("Nothing is waiting on you")).toBeInTheDocument();
  });

  it("shows a loading list, and a failure with a way to try again", () => {
    h.waiting.isLoading = true;
    show([]);
    expect(screen.getByLabelText("Loading what is waiting on you")).toBeInTheDocument();
    cleanup();
    h.waiting.isLoading = false;
    h.waiting.error = new Error("boom");
    show([]);
    expect(screen.getByText("What is waiting on you could not be loaded.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Try again/ }));
    expect(h.waiting.refetch).toHaveBeenCalled();
  });

  it("counts what needs the reader and names the kinds that could not be read", () => {
    show([approval, feedback], { total: 60, unavailable: ["mention"] });
    expect(screen.getByText("60 things need you, newest first")).toBeInTheDocument();
    expect(screen.getByText("Mentions could not be loaded. Everything else here is current.")).toBeInTheDocument();
    expect(screen.getByText("Showing the newest 2. Act on these and the rest appear.")).toBeInTheDocument();
    expect(within(screen.getByRole("list", { name: "Waiting on you" })).getAllByRole("listitem")).toHaveLength(2);
  });
});

describe("an approval row", () => {
  it("says who asked and why the reader decides, and approves in place", () => {
    show([approval]);
    const r = row("approval", "apr_1");
    expect(r).toHaveTextContent("sam@example.com asked. You are named as an approver on this request.");
    fireEvent.click(within(r).getByRole("button", { name: "Approve" }));
    expect(h.decideApproval.mutate).toHaveBeenCalledWith({ id: "apr_1", decision: "approve", comment: "" }, expect.anything());
    answer(h.decideApproval);
    expect(within(row("approval", "apr_1")).getByRole("status")).toHaveTextContent("Approved. sam@example.com has been told.");
  });

  it("declines with a comment, and reads Declined", () => {
    show([approval]);
    fireEvent.click(within(row("approval", "apr_1")).getByRole("button", { name: "Decline" }));
    fireEvent.change(screen.getByLabelText("Comment for the requester (optional)"), { target: { value: " not yet " } });
    fireEvent.click(within(row("approval", "apr_1")).getByRole("button", { name: "Decline" }));
    expect(h.decideApproval.mutate).toHaveBeenCalledWith({ id: "apr_1", decision: "deny", comment: "not yet" }, expect.anything());
    answer(h.decideApproval);
    expect(row("approval", "apr_1")).toHaveTextContent("Declined. sam@example.com has been told.");
  });

  it("says an administrator decides a request that does not name them", () => {
    useAuthStore.setState({ user: { user_id: "u", email: "root@example.com", persona: "admin", roles: [], is_admin: true } as never });
    show([approval]);
    expect(row("approval", "apr_1")).toHaveTextContent("You decide it as an administrator.");
    fireEvent.click(within(row("approval", "apr_1")).getByRole("button", { name: /Open/ }));
    expect(onNavigate).toHaveBeenCalledWith("/approvals/apr_1");
  });

  it("names who decided first, and offers Dismiss", async () => {
    h.apiFetch.mockResolvedValue({ status: "denied", decided_by: "lee@example.com" });
    show([approval]);
    fireEvent.click(within(row("approval", "apr_1")).getByRole("button", { name: "Approve" }));
    refuse(h.decideApproval, Object.assign(new Error("already decided"), { status: 409 }));
    await waitFor(() => expect(row("approval", "apr_1")).toHaveTextContent("Declined by lee@example.com. Nothing is left to do."));
    expect(h.apiFetch).toHaveBeenCalledWith("/approvals/apr_1");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    // Dismissed, the row is back to what the server lists.
    expect(within(row("approval", "apr_1")).getByRole("button", { name: "Approve" })).toBeInTheDocument();
  });

  it("shows the server's words for another refusal", () => {
    h.decideApproval.error = new Error("you are not an approver on this request");
    show([approval]);
    expect(screen.getByRole("alert")).toHaveTextContent("you are not an approver on this request");
  });
});

describe("an access request row", () => {
  it("says whose item and the message, and approves as viewer or editor", () => {
    show([access]);
    const r = row("access_request", "ar_1");
    expect(r).toHaveTextContent("An asset you own. “For the board deck”");
    fireEvent.click(within(r).getByRole("button", { name: /Approve as editor|As editor/ }));
    expect(h.decideAccess.mutate).toHaveBeenCalledWith({ id: "ar_1", decision: "editor" }, expect.anything());
    answer(h.decideAccess);
    expect(row("access_request", "ar_1")).toHaveTextContent(
      "Approved as editor. dana@example.com can open Q3 forecast now and has been told.",
    );
  });

  it("declines, and says someone else answered first", () => {
    show([access]);
    fireEvent.click(within(row("access_request", "ar_1")).getByRole("button", { name: "Decline" }));
    answer(h.decideAccess);
    expect(row("access_request", "ar_1")).toHaveTextContent("Declined. dana@example.com has been told.");
    cleanup();
    show([access]);
    fireEvent.click(within(row("access_request", "ar_1")).getByRole("button", { name: "Approve as viewer" }));
    refuse(h.decideAccess, Object.assign(new Error("answered"), { status: 409 }));
    expect(row("access_request", "ar_1")).toHaveTextContent("Someone else answered this request first. Nothing is left to do.");
  });
});

describe("a feedback row", () => {
  it("says who wrote on what, with its replies, status and sign-off", () => {
    show([feedback]);
    const r = row("feedback", "t1");
    expect(r).toHaveTextContent("ann@example.com on Q3 forecast. 2 replies.");
    expect(r).toHaveTextContent("ann@example.com: The March total double counts refunds.");
    expect(r).toHaveTextContent("Open");
    expect(r).toHaveTextContent("signoff a1");
  });

  it("replies in place", () => {
    show([feedback]);
    fireEvent.click(within(row("feedback", "t1")).getByRole("button", { name: "Reply" }));
    const box = screen.getByRole("textbox", { name: "Reply to ann@example.com" });
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    fireEvent.change(box, { target: { value: " Fixed in v2 " } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(h.append.mutate).toHaveBeenCalledWith({ threadId: "t1", event_type: "comment", body: "Fixed in v2" }, expect.anything());
    answer(h.append);
    expect(row("feedback", "t1")).toHaveTextContent("Reply sent.");
  });

  it("changes the status and says who is told when", () => {
    show([feedback]);
    fireEvent.keyDown(within(row("feedback", "t1")).getByRole("button", { name: "Status: Open" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: /Resolved/ }));
    expect(h.update.mutate).toHaveBeenCalledWith({ id: "t1", status: "resolved" }, expect.anything());
    const at = "2026-12-05T15:10:00Z";
    answer(h.update, { status_notice: { author: true, others: 0, at } });
    const time = new Date(at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    expect(row("feedback", "t1")).toHaveTextContent(`Resolved. ann@example.com is told at ${time}. Open the thread to undo it.`);
  });

  it("asks the author to validate, and shows a refusal in the server's words", () => {
    show([feedback]);
    fireEvent.click(within(row("feedback", "t1")).getByRole("button", { name: "Ask ann@example.com to validate" }));
    expect(h.askValidation.mutate).toHaveBeenCalledWith("t1", expect.anything());
    answer(h.askValidation);
    expect(row("feedback", "t1")).toHaveTextContent("Asked ann@example.com to validate. It is in their Waiting on you list.");
    cleanup();
    h.askValidation.error = new Error("ann@example.com can no longer open this item, so they cannot be asked to validate");
    show([feedback]);
    expect(screen.getByRole("alert")).toHaveTextContent("can no longer open this item");
  });

  it("offers no validation ask on the reader's own thread or one already asked", () => {
    show([entry({ ...feedback, record: { ...(feedback.record as object), author_email: "me@example.com" } })]);
    expect(screen.queryByRole("button", { name: /to validate/ })).toBeNull();
    cleanup();
    show([entry({ ...feedback, record: { ...(feedback.record as object), validation_state: "pending" } })]);
    expect(screen.queryByRole("button", { name: /to validate/ })).toBeNull();
  });

  it("opens the thread beside the list", () => {
    show([feedback]);
    fireEvent.click(within(row("feedback", "t1")).getByRole("button", { name: "Open thread" }));
    expect(onOpenThread).toHaveBeenCalledWith("t1");
  });
});

describe("a mention row", () => {
  it("says where and what, replies in place, and marks it read", () => {
    show([mention]);
    const r = row("mention", "41");
    expect(r).toHaveTextContent("On “Pricing page”. “@me can you look?”");
    fireEvent.click(within(r).getByRole("button", { name: "Reply" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Reply to ann@example.com" }), { target: { value: "On it" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(h.append.mutate).toHaveBeenCalledWith({ threadId: "t9", event_type: "comment", body: "On it" }, expect.anything());
    answer(h.append);
    expect(h.markRead.mutate).toHaveBeenCalledWith([41], expect.anything());
    answer(h.markRead);
    expect(row("mention", "41")).toHaveTextContent("Reply sent. Marked read.");
  });

  it("marks read without replying", () => {
    show([mention]);
    fireEvent.click(within(row("mention", "41")).getByRole("button", { name: "Mark read" }));
    answer(h.markRead);
    expect(row("mention", "41")).toHaveTextContent("Marked read.");
  });
});

describe("a validation row", () => {
  it("asks whether it is fixed and validates in place", () => {
    show([validation]);
    const r = row("validation", "t2");
    expect(r).toHaveTextContent("Is “Broken link” fixed?");
    expect(r).toHaveTextContent("Feedback you raised on Onboarding was marked Resolved, and you are asked to confirm.");
    fireEvent.click(within(r).getByRole("button", { name: "Validate" }));
    expect(h.respond.mutate).toHaveBeenCalledWith({ threadId: "t2", result: "validated", reason: undefined }, expect.anything());
    answer(h.respond);
    expect(row("validation", "t2")).toHaveTextContent("Validated. Thank you for confirming.");
  });

  it("disputes only with a reason", () => {
    show([validation]);
    fireEvent.click(within(row("validation", "t2")).getByRole("button", { name: "Dispute" }));
    const dispute = within(row("validation", "t2")).getByRole("button", { name: "Dispute" });
    expect(dispute).toBeDisabled();
    fireEvent.change(screen.getByRole("textbox", { name: "Dispute reason" }), { target: { value: "Still 404s" } });
    fireEvent.click(dispute);
    expect(h.respond.mutate).toHaveBeenCalledWith({ threadId: "t2", result: "disputed", reason: "Still 404s" }, expect.anything());
    answer(h.respond);
    expect(row("validation", "t2")).toHaveTextContent("Disputed. The thread is open again.");
  });
});

describe("an insight row", () => {
  it("says who captured it and opens the review", () => {
    show([insight]);
    const r = row("insight", "in_1");
    expect(r).toHaveTextContent("Captured by lee@example.com. Waiting for review.");
    fireEvent.click(within(r).getByRole("button", { name: "Open review" }));
    expect(onNavigate).toHaveBeenCalledWith("/knowledge#insights");
  });
});

describe("merged", () => {
  it("keeps an acted-on row the refresh dropped, in time order", () => {
    const a = entry({ id: "a", since: "2026-12-05T10:00:00Z" });
    const b = entry({ id: "b", since: "2026-12-05T12:00:00Z" });
    const c = entry({ id: "c", since: "2026-12-05T11:00:00Z" });
    expect(merged([a, b], {})).toEqual([a, b]);
    expect(merged([b, a], { "feedback:c": { entry: c } }).map((e) => e.id)).toEqual(["b", "c", "a"]);
    expect(merged([a], { "feedback:a": { entry: a } })).toEqual([a]);
  });
});
