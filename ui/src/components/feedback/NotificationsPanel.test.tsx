import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import type { NotificationHistory, NotificationItem } from "@/api/portal/hooks";

const markRead = vi.fn();

vi.mock("@/api/portal/hooks", () => ({
  useMyNotifications: vi.fn(),
  useUnreadNotificationCount: vi.fn(),
  useMarkNotificationsRead: () => ({ mutate: markRead, isPending: false }),
}));

import { useMyNotifications, useUnreadNotificationCount } from "@/api/portal/hooks";
import { NotificationsPanel } from "./NotificationsPanel";

const mockUseHistory = vi.mocked(useMyNotifications);
const mockUnread = vi.mocked(useUnreadNotificationCount);
const refetch = vi.fn();
const navigate = vi.fn();
const openThread = vi.fn();

function item(overrides: Partial<NotificationItem> = {}): NotificationItem {
  return {
    id: 1,
    category: "share",
    kind: "share",
    subject: 'alice@example.com shared "Q3 Revenue" with you',
    item_title: "Q3 Revenue",
    actor: "alice@example.com",
    received_at: new Date().toISOString(),
    unread: false,
    ...overrides,
  };
}

function history(overrides: Partial<NotificationHistory> = {}): NotificationHistory {
  return { data: [item()], total: 1, page: 1, per_page: 20, retention_days: 90, ...overrides };
}

function show(data?: NotificationHistory, state: { isLoading?: boolean; error?: unknown } = {}, feedback = true) {
  mockUseHistory.mockReturnValue({
    data,
    isLoading: state.isLoading ?? false,
    error: state.error ?? null,
    refetch,
  } as unknown as ReturnType<typeof useMyNotifications>);
  render(<NotificationsPanel onNavigate={navigate} onOpenThread={feedback ? openThread : undefined} />);
}

function unreadCount(n: number) {
  mockUnread.mockReturnValue({ data: { unread: n } } as ReturnType<typeof useUnreadNotificationCount>);
}

beforeEach(() => {
  vi.clearAllMocks();
  unreadCount(0);
});

afterEach(cleanup);

describe("NotificationsPanel (#2906)", () => {
  it("lists what the person was told, with its kind and when, and no delivery state", () => {
    show(history({ data: [item({ excerpt: "Here is the breakdown.", persona: "finance" })] }));
    expect(screen.getByText(/shared "Q3 Revenue" with you/)).toBeInTheDocument();
    expect(screen.getByText("Here is the breakdown. You are in finance.")).toBeInTheDocument();
    expect(screen.getByText("Share")).toBeInTheDocument();
    expect(screen.getByText("Just now")).toBeInTheDocument();
    expect(screen.queryByText(/Sent|Not delivered|Failed/)).not.toBeInTheDocument();
  });

  it("names the automation a message came from, and opens its report (#3044)", () => {
    const report = item({
      id: 7, category: "message", kind: "message", subject: "Dana Reyes sent you Weekly store report", item_id: "a1",
      automation: "weekly-report", excerpt: "Bookings are up 6%.", link: "/portal/assets/a1", unread: true,
    });
    show(history({ data: [report, item({ id: 8, category: "message", kind: "message", subject: "Dana Reyes sent you Hello" })] }));
    expect(screen.getByText("from the automation weekly-report")).toBeInTheDocument();
    expect(screen.getAllByText("Open report")).toHaveLength(1);
    fireEvent.click(screen.getByText("Open report"));
    expect(markRead).toHaveBeenCalledWith([7]);
    expect(navigate).toHaveBeenCalledWith("/assets/a1");
  });

  it("states how long notifications are kept", () => {
    show(history({ retention_days: 90 }));
    expect(screen.getByText("Showing 1-1 of 1. Notifications are kept for 90 days.")).toBeInTheDocument();
  });

  it("explains the empty list", () => {
    show(history({ data: [], total: 0 }));
    expect(screen.getByText(/No notifications yet/)).toBeInTheDocument();
  });

  it("says when every notification is read, and shows them all again", () => {
    unreadCount(0);
    show(history({ data: [], total: 0 }));
    fireEvent.click(screen.getByRole("button", { name: /Unread/ }));
    expect(screen.getByText("You have read everything.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect(mockUseHistory).toHaveBeenLastCalledWith({ page: 1, per_page: 20, unread: false, category: "" });
  });

  it("reports a load failure with a way to try again", () => {
    show(undefined, { error: new Error("boom") });
    expect(screen.getByText("Notifications could not be loaded.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Try again/ }));
    expect(refetch).toHaveBeenCalled();
  });

  it("filters by kind and by unread, from the first page", () => {
    unreadCount(2);
    show(history({ total: 45 }));
    fireEvent.click(screen.getByRole("button", { name: /Next/ }));
    expect(mockUseHistory).toHaveBeenLastCalledWith({ page: 2, per_page: 20, unread: false, category: "" });
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Kind" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("option", { name: "Mentions" }));
    expect(mockUseHistory).toHaveBeenLastCalledWith({ page: 1, per_page: 20, unread: false, category: "mention" });
    fireEvent.click(screen.getByRole("button", { name: /Unread/ }));
    expect(mockUseHistory).toHaveBeenLastCalledWith({ page: 1, per_page: 20, unread: true, category: "mention" });
  });

  it("pages only when there is more than one page", () => {
    show(history());
    expect(screen.queryByRole("button", { name: /Next/ })).not.toBeInTheDocument();
  });

  it("marks every notification read", () => {
    unreadCount(3);
    show(history());
    fireEvent.click(screen.getByRole("button", { name: /Mark all read/ }));
    expect(markRead).toHaveBeenCalledWith([]);
  });

  it("offers no mark-all when nothing is unread", () => {
    show(history());
    expect(screen.queryByRole("button", { name: /Mark all read/ })).not.toBeInTheDocument();
  });

  it("opening one marks it read and goes where it links", () => {
    show(history({ data: [item({ id: 7, unread: true, link: "/portal/assets/a1" })] }));
    expect(screen.getByLabelText("Unread")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("notification-7"));
    expect(markRead).toHaveBeenCalledWith([7]);
    expect(navigate).toHaveBeenCalledWith("/assets/a1");
  });

  it("opens a thread beside the list", () => {
    show(history({ data: [item({ id: 8, link: "/portal/feedback#thread-t1" })] }));
    fireEvent.click(screen.getByTestId("notification-8"));
    expect(openThread).toHaveBeenCalledWith("t1");
    expect(navigate).not.toHaveBeenCalled();
    expect(markRead).not.toHaveBeenCalled();
  });

  it("follows a thread link as a page for a persona without Feedback", () => {
    show(history({ data: [item({ id: 9, link: "/portal/feedback#thread-t1" })] }), {}, false);
    fireEvent.click(screen.getByTestId("notification-9"));
    expect(navigate).toHaveBeenCalledWith("/feedback#thread-t1");
  });
});
