import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import type { ThreadEvent } from "@/api/portal/types";

const editMutate = vi.fn();
const deleteMutate = vi.fn();

vi.mock("@/api/portal/hooks", () => ({
  useEditThreadEvent: () => ({
    mutate: editMutate,
    isPending: false,
    isError: false,
  }),
  useDeleteThreadEvent: () => ({
    mutate: deleteMutate,
    isPending: false,
    isError: false,
  }),
  useMentionCandidates: vi.fn(() => ({ data: { candidates: [] } })),
  useMentionEligibility: vi.fn(() => ({})),
  useDirectoryUsers: vi.fn(() => ({ data: { users: [], total: 0 } })),
  useDirectoryNames: vi.fn(() => ({})),
}));

vi.mock("@/stores/auth", () => ({
  useAuthStore: (sel: (s: { user: { email: string } }) => unknown) =>
    sel({ user: { email: "me@example.com" } }),
}));

import { ThreadTimeline } from "./ThreadTimeline";

function event(overrides: Partial<ThreadEvent> = {}): ThreadEvent {
  return {
    id: "evt_1",
    thread_id: "t1",
    event_type: "comment",
    author_id: "me",
    author_email: "me@example.com",
    body: "the total is wrong",
    created_at: "2026-11-01T10:00:00Z",
    ...overrides,
  };
}

function show(events: ThreadEvent[], canRemoveAny = false) {
  render(
    <ThreadTimeline
      events={events}
      isLoading={false}
      threadId="t1"
      target={{ type: "asset", id: "a1" }}
      canRemoveAny={canRemoveAny}
    />,
  );
}

// What a message's own menu offers, opened: nothing when it has no menu.
function offered(): string[] {
  const more = screen.queryByRole("button", { name: /^More for/ });
  if (!more) return [];
  fireEvent.pointerDown(more, { button: 0, ctrlKey: false, pointerType: "mouse" });
  return screen.getAllByRole("menuitem").map((i) => i.textContent ?? "");
}
function choose(name: string) {
  offered();
  fireEvent.click(screen.getByRole("menuitem", { name }));
}

beforeEach(() => {
  editMutate.mockReset();
  deleteMutate.mockReset();
});
afterEach(cleanup);

// #2514: a message's author edits and deletes it; the target's owner deletes
// any; a decision is never offered for change.
describe("ThreadTimeline message changes", () => {
  it("offers the author edit and delete on their own comment", () => {
    show([event()]);
    expect(offered()).toEqual(["Edit", "Delete"]);
  });

  it("offers nothing on someone else's comment", () => {
    show([event({ author_email: "other@example.com" })]);
    expect(offered()).toEqual([]);
  });

  it("offers the target's owner delete but not edit on someone else's comment", () => {
    show([event({ author_email: "other@example.com" })], true);
    expect(offered()).toEqual(["Delete"]);
  });

  it("never offers to change an approval", () => {
    show([event({ event_type: "approval", body: undefined })], true);
    expect(offered()).toEqual([]);
  });

  it("shows a deleted message in its place, with no text and no actions", () => {
    show([event({ body: undefined, deleted_at: "2026-11-02T10:00:00Z" })]);
    expect(screen.getByText("Message deleted")).toBeInTheDocument();
    expect(offered()).toEqual([]);
  });

  it("marks an edited message", () => {
    show([event({ edited_at: "2026-11-02T10:00:00Z" })]);
    expect(screen.getByText(/edited/)).toBeInTheDocument();
  });

  it("saves an edit", () => {
    show([event()]);
    choose("Edit");
    fireEvent.change(screen.getByLabelText("Edit message"), {
      target: { value: "the Q4 total is wrong" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(editMutate).toHaveBeenCalledWith(
      { threadId: "t1", eventId: "evt_1", body: "the Q4 total is wrong" },
      expect.anything(),
    );
  });

  it("cancels an edit", () => {
    show([event()]);
    choose("Edit");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByText("the total is wrong")).toBeInTheDocument();
    expect(editMutate).not.toHaveBeenCalled();
  });

  it("asks before deleting", () => {
    show([event()]);
    choose("Delete");
    expect(screen.getByText("Delete your message?")).toBeInTheDocument();
    expect(deleteMutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Delete message" }));
    expect(deleteMutate).toHaveBeenCalledWith({ threadId: "t1", eventId: "evt_1" }, expect.anything());
  });

  it("offers nothing without a thread to change", () => {
    render(<ThreadTimeline events={[event()]} isLoading={false} />);
    expect(offered()).toEqual([]);
  });
});

describe("ThreadTimeline lines and cards (#2532)", () => {
  it("draws a status change as a line, not a card, and offers its Undo", () => {
    const onUndo = vi.fn();
    render(
      <ThreadTimeline
        events={[
          event(),
          event({ id: "evt_2", event_type: "status_change", body: undefined, metadata: { old_status: "open", new_status: "acknowledged" } }),
        ]}
        isLoading={false}
        threadId="t1"
        target={{ type: "asset", id: "a1" }}
        undoableId="evt_2"
        onUndo={onUndo}
      />,
    );
    expect(screen.getByTestId("timeline-card-evt_1")).toHaveTextContent("the total is wrong");
    expect(screen.queryByTestId("timeline-card-evt_2")).toBeNull();
    const line = screen.getByTestId("timeline-line-evt_2");
    expect(line).toHaveTextContent("You set this to Seen");
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(onUndo).toHaveBeenCalledWith("evt_2");
  });

  it("folds the middle of a long conversation away until it is asked for", () => {
    render(<ThreadTimeline events={Array.from({ length: 30 }, (_x, i) => event({ id: `e${i}`, body: `Reply ${i}` }))} isLoading={false} />);
    expect(screen.getAllByTestId(/^timeline-card/)).toHaveLength(11);
    expect(screen.getByText("Reply 0")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show 19 earlier replies" }));
    expect(screen.getAllByTestId(/^timeline-card/)).toHaveLength(30);
  });

  it("says a rating in stars, and who answered whether it is fixed", () => {
    render(
      <ThreadTimeline
        isLoading={false}
        events={[
          event({ event_type: "rating", rating: 4, body: undefined }),
          event({ id: "v", event_type: "validation_result", author_email: "sam@example.com", body: "Still three.", metadata: { result: "disputed" } }),
        ]}
      />,
    );
    expect(screen.getByRole("img", { name: "4 of 5 stars" })).toBeInTheDocument();
    expect(screen.getByText("sam@example.com says this is still wrong.")).toBeInTheDocument();
    expect(screen.getByText("“Still three.”")).toBeInTheDocument();
  });
});
