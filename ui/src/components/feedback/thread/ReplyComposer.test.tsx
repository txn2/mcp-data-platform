import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const append = vi.fn();
const update = vi.fn();

vi.mock("@/api/portal/hooks", () => ({
  useAppendThreadEvent: () => ({ mutate: append, isPending: false, isError: false }),
  useUpdateThread: () => ({ mutate: update, isPending: false, isError: false }),
  useMentionCandidates: vi.fn(() => ({ data: { candidates: [] } })),
  useMentionEligibility: vi.fn(() => ({})),
  useDirectoryUsers: vi.fn(() => ({ data: { users: [], total: 0 } })),
  useDirectoryNames: vi.fn(() => ({})),
}));

vi.mock("@/stores/auth", () => ({
  useAuthStore: (sel: (s: { user: { email: string } }) => unknown) => sel({ user: { email: "me@example.com" } }),
}));

import type { Thread } from "@/api/portal/types";
import { ReplyComposer } from "./ReplyComposer";

const thread = {
  id: "t1", kind: "question", target_type: "asset", asset_id: "a1", author_id: "b", author_email: "b@example.com",
  status: "open", requires_resolution: false, validation_state: "none", created_at: "", updated_at: "",
} as Thread;

beforeEach(() => {
  append.mockReset();
  update.mockReset();
  try {
    sessionStorage.clear();
  } catch {
    // no storage in this environment
  }
});

describe("ReplyComposer (#2532)", () => {
  it("is one line until something is written, then has its formatting and buttons", () => {
    render(<ReplyComposer threadId="t1" thread={thread} mayResolve />);
    expect(screen.getByLabelText("Reply")).toHaveAttribute("rows", "1");
    expect(screen.queryByRole("button")).toBeNull();
    fireEvent.change(screen.getByLabelText("Reply"), { target: { value: "bold" } });
    for (const name of ["Bold", "Italic", "Code", "Link", "List", "Preview", "Reply", "Reply and resolve"]) {
      expect(screen.getByRole("button", { name })).toBeInTheDocument();
    }
  });

  it("opens a closed thread again for someone who may, and says what happens for everyone else", () => {
    append.mockImplementation((_input, opts: { onSuccess: () => void }) => opts.onSuccess());
    const closed = { ...thread, status: "resolved" } as Thread;
    const { unmount } = render(<ReplyComposer threadId="t1" thread={closed} mayResolve />);
    expect(screen.getByText("This is closed. A reply opens it again.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Reply"), { target: { value: "still off" } });
    fireEvent.click(screen.getByRole("button", { name: "Reply" }));
    expect(update).toHaveBeenCalledWith({ id: "t1", status: "open" });
    unmount();
    update.mockReset();
    render(<ReplyComposer threadId="t1" thread={closed} mayResolve={false} />);
    expect(screen.getByText("This is closed. Your reply is added, and it stays closed.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Reply"), { target: { value: "still off" } });
    fireEvent.click(screen.getByRole("button", { name: "Reply" }));
    expect(update).not.toHaveBeenCalled();
  });

  it("replies and resolves for a moderator, writing the comment and the resolution", () => {
    append.mockImplementation((_input, opts: { onSuccess: () => void }) => opts.onSuccess());
    render(<ReplyComposer threadId="t1" thread={thread} mayResolve />);
    fireEvent.change(screen.getByLabelText("Reply"), { target: { value: " fixed in v3 " } });
    fireEvent.click(screen.getByRole("button", { name: "Reply and resolve" }));
    expect(append).toHaveBeenCalledWith({ threadId: "t1", event_type: "comment", body: "fixed in v3" }, expect.anything());
    expect(update).toHaveBeenCalledWith({ id: "t1", status: "resolved" });
    expect(screen.getByLabelText("Reply")).toHaveValue("");
  });

  it("offers no Reply and resolve to a reader who does not moderate, or on a closed thread", () => {
    const { unmount } = render(<ReplyComposer threadId="t1" thread={thread} mayResolve={false} />);
    expect(screen.queryByRole("button", { name: "Reply and resolve" })).toBeNull();
    unmount();
    render(<ReplyComposer threadId="t1" thread={{ ...thread, status: "resolved" }} mayResolve />);
    expect(screen.queryByRole("button", { name: "Reply and resolve" })).toBeNull();
  });

  it("keeps a reply that was started for when the thread is opened again", () => {
    const { unmount } = render(<ReplyComposer threadId="t1" thread={thread} mayResolve={false} />);
    fireEvent.change(screen.getByLabelText("Reply"), { target: { value: "half written" } });
    unmount();
    render(<ReplyComposer threadId="t1" thread={thread} mayResolve={false} />);
    expect(screen.getByLabelText("Reply")).toHaveValue("half written");
  });
});
