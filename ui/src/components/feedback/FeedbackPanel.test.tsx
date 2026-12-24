import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

vi.mock("@/api/portal/hooks", () => ({
  useSignoff: () => ({ data: undefined }),
  useInfiniteThreads: () => ({
    data: { data: [{ id: "t1", status: "open", requires_resolution: true }] },
    isLoading: false,
    hasNextPage: false,
    isFetchingNextPage: false,
    fetchNextPage: vi.fn(),
  }),
}));
vi.mock("./useTextQuoteAnchor", () => ({ useTextQuoteAnchor: () => ({ availableAnchor: null }) }));
vi.mock("./ThreadList", () => ({
  ThreadList: ({ onSelect }: { onSelect: (id: string) => void }) => (
    <button type="button" onClick={() => onSelect("t1")}>
      open thread t1
    </button>
  ),
}));
vi.mock("./ThreadDetail", () => ({
  ThreadDetail: ({ sheet, threadId }: { sheet?: unknown; threadId: string }) => (
    <div>
      thread {threadId} {sheet ? "on the sheet" : "in the column"}
    </div>
  ),
}));

import { FeedbackPanel } from "./FeedbackPanel";

const target = { type: "asset", id: "a1", name: "Weekly sales" } as const;

// #2705: on a phone's sheet the panel carries a handle and a size button, and
// an open thread's own row replaces the panel's header; beside the page it is
// as it was.
describe("FeedbackPanel", () => {
  it("on a sheet: a handle, the size button, and the thread's row in place of the header", () => {
    const sheet = { size: "default" as const, setSize: vi.fn() };
    render(<FeedbackPanel target={target} canModerate={false} onClose={vi.fn()} sheet={sheet} />);
    expect(screen.getByTestId("sheet-handle")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Make the feedback sheet bigger" })).toHaveLength(2);
    expect(screen.getByText(/1 open · 1 need resolution/)).toBeInTheDocument();
    fireEvent.click(screen.getByText("open thread t1"));
    expect(screen.getByText("thread t1 on the sheet")).toBeInTheDocument();
    expect(screen.queryByText(/1 open/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Close feedback" })).toBeNull();
  });

  it("beside the page: the header stays over an open thread, with no handle", () => {
    render(<FeedbackPanel target={target} canModerate={false} onClose={vi.fn()} />);
    expect(screen.queryByTestId("sheet-handle")).toBeNull();
    expect(screen.queryByRole("button", { name: "Make the feedback sheet bigger" })).toBeNull();
    fireEvent.click(screen.getByText("open thread t1"));
    expect(screen.getByText("thread t1 in the column")).toBeInTheDocument();
    expect(screen.getByText(/1 open/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Close feedback" })).toBeInTheDocument();
  });

  // #2906: a notification's link opens the panel on its thread.
  it("opens on the thread it is handed", () => {
    render(<FeedbackPanel target={target} canModerate={false} onClose={vi.fn()} initialThreadId="t7" />);
    expect(screen.getByText("thread t7 in the column")).toBeInTheDocument();
    expect(screen.queryByText("open thread t1")).toBeNull();
  });

  // #3575: an archived work item's discussion is read, not joined.
  it("says why it is only read, and offers no new thread", () => {
    render(<FeedbackPanel target={target} canModerate readOnly="This work item is archived." />);
    expect(screen.getByText("This work item is archived.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New/ })).toBeNull();
    fireEvent.click(screen.getByText("open thread t1"));
    expect(screen.getByText("thread t1 in the column")).toBeInTheDocument();
    expect(screen.getByText("This work item is archived.")).toBeInTheDocument();
  });
});
