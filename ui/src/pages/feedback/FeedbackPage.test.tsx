import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";

let feedbackArea = true;

vi.mock("@/api/portal/hooks", () => ({
  useWaiting: () => ({ data: { total: 3 } }),
  useUnreadNotificationCount: () => ({ data: { unread: 2 } }),
  useGeneralFeedbackReach: () => ({ data: { reaches_someone: true } }),
}));
vi.mock("@/hooks/usePortalAccess", () => ({ usePortalAccess: () => ({ feedback: feedbackArea }) }));
vi.mock("@/components/inbox/WaitingPanel", () => ({ WaitingPanel: () => <div>waiting on you</div> }));
vi.mock("@/components/feedback/ActivityFeed", () => ({ ActivityFeed: () => <div>recent activity</div> }));
vi.mock("@/components/feedback/FeedbackPanel", () => ({ FeedbackPanel: () => <div>general channel</div> }));
vi.mock("@/components/feedback/NotificationsPanel", () => ({
  NotificationsPanel: ({ onOpenThread }: { onOpenThread?: (id: string) => void }) => (
    <div>notifications {onOpenThread ? "with threads" : "without threads"}</div>
  ),
}));
vi.mock("@/components/feedback/NewThreadForm", () => ({ NewThreadForm: () => <div>new thread form</div> }));
vi.mock("@/components/feedback/ThreadSlideOver", () => ({
  ThreadSlideOver: ({ threadId, onClose }: { threadId: string; onClose: () => void }) => (
    <div>
      thread {threadId}
      <button type="button" onClick={onClose}>
        Close thread
      </button>
    </div>
  ),
}));

import { FeedbackPage } from "./FeedbackPage";

const tab = (name: RegExp) => screen.getByRole("tab", { name });

describe("FeedbackPage, the Inbox (#2907)", () => {
  beforeEach(() => {
    feedbackArea = true;
  });
  afterEach(() => window.history.replaceState(null, "", "/portal/feedback"));

  it("opens on Waiting on you, with what is waiting and what is unread counted", () => {
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(tab(/Waiting on you/)).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("waiting on you")).toBeInTheDocument();
    expect(screen.getByLabelText("3 waiting")).toBeInTheDocument();
    expect(screen.getByLabelText("2 unread")).toBeInTheDocument();
    for (const name of [/Recent/, /General/, /Notifications/]) expect(tab(name)).toBeInTheDocument();
  });

  it("opens the tab the address names and writes the tab it moves to", () => {
    window.history.replaceState(null, "", "/portal/feedback#notifications");
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(tab(/Notifications/)).toHaveAttribute("aria-selected", "true");
    fireEvent.mouseDown(tab(/Recent/));
    fireEvent.click(tab(/Recent/));
    expect(window.location.hash).toBe("#recent");
  });

  it("leaves an address that names no tab or thread on Waiting on you", () => {
    window.history.replaceState(null, "", "/portal/feedback#access-requests");
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(screen.queryByText(/^thread /)).toBeNull();
    expect(tab(/Waiting on you/)).toHaveAttribute("aria-selected", "true");
  });

  it("opens the thread an email links to beside the list, and forgets it when closed", () => {
    window.history.replaceState(null, "", "/portal/feedback#thread-th_42");
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByText("thread th_42")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Close thread" }));
    expect(screen.queryByText("thread th_42")).toBeNull();
    expect(window.location.hash).toBe("#waiting");
  });

  it("opens a thread linked while the page is open", () => {
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(screen.queryByText(/^thread /)).toBeNull();
    act(() => {
      window.history.replaceState(null, "", "/portal/feedback#thread-th_7");
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(screen.getByText("thread th_7")).toBeInTheDocument();
  });

  it("tells the author of a new post where it goes", () => {
    render(<FeedbackPage onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /New feedback/ }));
    expect(screen.getByText("It is sent to the people who handle feedback.")).toBeInTheDocument();
  });
});

describe("FeedbackPage for a persona without Feedback (#2907)", () => {
  beforeEach(() => {
    feedbackArea = false;
  });
  afterEach(() => window.history.replaceState(null, "", "/portal/feedback"));

  it("has Waiting on you and Notifications, and no threads", () => {
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(tab(/Waiting on you/)).toBeInTheDocument();
    expect(tab(/Notifications/)).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /Recent/ })).toBeNull();
    expect(screen.queryByRole("tab", { name: /General/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /New feedback/ })).toBeNull();
  });

  it("opens no thread and no Recent from the address", () => {
    window.history.replaceState(null, "", "/portal/feedback#thread-th_42");
    const { unmount } = render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(screen.queryByText(/^thread /)).toBeNull();
    unmount();
    window.history.replaceState(null, "", "/portal/feedback#recent");
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(tab(/Waiting on you/)).toHaveAttribute("aria-selected", "true");
  });

  it("gives Notifications no thread opener", () => {
    window.history.replaceState(null, "", "/portal/feedback#notifications");
    render(<FeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByText("notifications without threads")).toBeInTheDocument();
  });
});
