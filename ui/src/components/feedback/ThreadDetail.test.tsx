import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";

vi.mock("@/api/portal/hooks", () => ({
  useThread: vi.fn(),
  useMarkReadAbout: vi.fn(),
  useThreadEvents: vi.fn(() => ({ data: [], isLoading: false })),
  useThreadChain: vi.fn(),
  useAppendThreadEvent: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  useUpdateThread: vi.fn(() => ({ mutate: vi.fn(), isPending: false })),
  useUndoStatusChange: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  useDirectoryNames: vi.fn(() => ({})),
  useDeleteThreadEvent: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  useEditThreadEvent: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  STATUS_UNDO_MS: 600_000,
  useDeleteThread: vi.fn(() => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false, isError: false })),
  useRespondValidation: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  useRequestValidation: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
  useCaptureThreadInsight: vi.fn(() => ({ mutate: vi.fn(), isPending: false, isError: false })),
  // The reply box and the timeline resolve mentions through these (#627).
  useMentionCandidates: vi.fn(() => ({ data: { candidates: [] } })),
  useMentionEligibility: vi.fn(() => ({})),
  useDirectoryUsers: vi.fn(() => ({ data: { users: [], total: 0 } })),
}));

vi.mock("@/stores/auth", () => ({
  useAuthStore: (sel: (s: { user: { email: string; is_admin: boolean } }) => unknown) =>
    sel({ user: { email: "viewer@example.com", is_admin: false } }),
}));

import { act, cleanup, fireEvent } from "@testing-library/react";
import { ThreadDetail } from "./ThreadDetail";
import {
  useMarkReadAbout,
  useThread,
  useThreadChain,
  useThreadEvents,
  useRespondValidation,
  useRequestValidation,
  useUpdateThread,
} from "@/api/portal/hooks";

const mockUseThread = vi.mocked(useThread);
const mockUseThreadEvents = vi.mocked(useThreadEvents);
const mockUseRequestValidation = vi.mocked(useRequestValidation);
const mockUseUpdateThread = vi.mocked(useUpdateThread);
const mockUseThreadChain = vi.mocked(useThreadChain);
const mockUseRespondValidation = vi.mocked(useRespondValidation);

function baseThread(overrides: Record<string, unknown> = {}) {
  return {
    id: "t1",
    kind: "correction",
    target_type: "asset",
    asset_id: "a1",
    author_id: "sme@example.com",
    author_email: "sme@example.com",
    status: "resolved",
    requires_resolution: true,
    validation_state: "none",
    created_at: "2026-06-04T13:00:00Z",
    updated_at: "2026-06-04T18:45:00Z",
    ...overrides,
  };
}

describe("ThreadDetail marks what it opens read (#2906)", () => {
  it("marks the reader's notifications about the thread read once it has loaded", () => {
    const mark = vi.mocked(useMarkReadAbout);
    mark.mockClear();
    mockUseThreadChain.mockReturnValue({ data: undefined } as never);
    mockUseThread.mockReturnValue({ data: undefined } as never);
    const { rerender } = render(<ThreadDetail threadId="t1" canModerate={false} onBack={vi.fn()} onDeleted={vi.fn()} />);
    expect(mark).toHaveBeenLastCalledWith(undefined);
    mockUseThread.mockReturnValue({ data: baseThread() } as never);
    rerender(<ThreadDetail threadId="t1" canModerate={false} onBack={vi.fn()} onDeleted={vi.fn()} />);
    expect(mark).toHaveBeenLastCalledWith("t1");
    cleanup();
  });
});

describe("ThreadDetail knowledge chain", () => {
  it("renders the insight and changeset chain when the thread is linked", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ insight_id: "ins_abc123def456" }) } as never);
    mockUseThreadChain.mockReturnValue({
      data: {
        thread_id: "t1",
        insight_id: "ins_abc123def456",
        changesets: [
          {
            id: "cs_1",
            target_urn: "urn:li:dataset:(urn:li:dataPlatform:trino,hive.sales.churn,PROD)",
            change_type: "update_description",
            created_at: "2026-06-04T18:45:00Z",
            rolled_back: false,
          },
        ],
      },
      isLoading: false,
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.getByText("Knowledge chain")).toBeInTheDocument();
    expect(screen.getByText("update_description")).toBeInTheDocument();
    expect(
      screen.getByText("urn:li:dataset:(urn:li:dataPlatform:trino,hive.sales.churn,PROD)"),
    ).toBeInTheDocument();
  });

  it("shows no chain panel for a thread without an insight", () => {
    mockUseThread.mockReturnValue({ data: baseThread() } as never);
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.queryByText("Knowledge chain")).not.toBeInTheDocument();
  });

  it("notes when a linked insight has produced no changes yet", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ insight_id: "ins_xyz" }) } as never);
    mockUseThreadChain.mockReturnValue({
      data: { thread_id: "t1", insight_id: "ins_xyz", changesets: [] },
      isLoading: false,
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.getByText(/no catalog changes applied/i)).toBeInTheDocument();
  });
});

describe("ThreadDetail validation control (#603)", () => {
  it("lets the feedback author validate or dispute a pending request", () => {
    const respond = vi.fn();
    mockUseRespondValidation.mockReturnValue({ mutate: respond, isPending: false, isError: false } as never);
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);
    // Author matches the mocked auth user; validation is pending.
    mockUseThread.mockReturnValue({
      data: baseThread({ author_email: "viewer@example.com", validation_state: "pending" }),
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.getByText(/your validation was requested/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /validate/i }));
    expect(respond).toHaveBeenCalledWith({ threadId: "t1", result: "validated", reason: undefined });
  });

  it("hides the control when the viewer is not the author", () => {
    mockUseRespondValidation.mockReturnValue({ mutate: vi.fn(), isPending: false, isError: false } as never);
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);
    mockUseThread.mockReturnValue({
      data: baseThread({ author_email: "someone-else@example.com", validation_state: "pending" }),
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    expect(screen.queryByText(/your validation was requested/i)).not.toBeInTheDocument();
  });
});

// #2705: on a phone's sheet the subject and comments scroll as one surface,
// the timeline has no scroll box of its own, and the reply box is one row.
describe("ThreadDetail on a phone's sheet", () => {
  it("scrolls the subject and timeline as one surface over a collapsed reply row", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ status: "open" }) } as never);
    const sheet = { size: "default" as const, setSize: vi.fn() };
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} sheet={sheet} onClose={() => {}} />);
    const scroll = screen.getByTestId("thread-scroll");
    expect(scroll.className).toContain("overflow-auto");
    expect(scroll.contains(screen.getByText(/sme@example.com ·/))).toBe(true);
    expect(screen.getByTestId("thread-timeline").className).not.toContain("overflow-auto");
    expect(screen.getByRole("button", { name: "Reply…" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Reply")).toBeNull();
    expect(screen.getByTestId("thread-sheet-row")).toBeInTheDocument();
  });

  it("follows the comments with what may be done with the thread, which beside the page comes first", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ insight_id: "ins_1" }) } as never);
    mockUseThreadChain.mockReturnValue({
      data: { thread_id: "t1", insight_id: "ins_1", changesets: [] },
      isLoading: false,
    } as never);
    const sheet = { size: "default" as const, setSize: vi.fn() };
    const { unmount } = render(
      <ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} sheet={sheet} onClose={() => {}} />,
    );
    const after = (a: Element, b: Element) => Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_PRECEDING);
    expect(after(screen.getByText("Knowledge chain"), screen.getByTestId("thread-timeline"))).toBe(true);
    unmount();
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    expect(after(screen.getByTestId("thread-timeline"), screen.getByText("Knowledge chain"))).toBe(true);
  });

  it("beside the page keeps the timeline's own scroll and the open reply box", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ status: "open" }) } as never);
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    expect(screen.getByTestId("thread-scroll").className).toBe("contents");
    expect(screen.getByTestId("thread-timeline").className).toContain("overflow-auto");
    expect(screen.getByLabelText("Reply").className).toContain("min-h-[150px]");
  });
});

// #2908: asking the author to validate from the thread, who it then waits on,
// the General feedback list's status control, and who a status change tells.
describe("ThreadDetail thread rules shared with agents (#2908)", () => {
  function showThread(overrides: Record<string, unknown>, events: unknown[] = []) {
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);
    mockUseThreadEvents.mockReturnValue({ data: events, isLoading: false } as never);
    mockUseThread.mockReturnValue({ data: baseThread(overrides) } as never);
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
  }

  it("asks the author to validate, and shows a refusal in the server's words", () => {
    const ask = vi.fn();
    mockUseRequestValidation.mockReturnValue({ mutate: ask, isPending: false, error: null } as never);
    showThread({ permissions: { request_validation: true } });
    fireEvent.click(screen.getByRole("button", { name: "Ask sme@example.com to validate" }));
    expect(ask).toHaveBeenCalledWith("t1");
    cleanup();
    mockUseRequestValidation.mockReturnValue({
      mutate: ask,
      isPending: false,
      error: new Error("sme@example.com can no longer open this item, so they cannot be asked to validate"),
    } as never);
    showThread({ permissions: { request_validation: true } });
    expect(screen.getByRole("alert")).toHaveTextContent("can no longer open this item");
  });

  it("offers no ask to someone the thread does not allow it", () => {
    showThread({ permissions: { request_validation: false } });
    expect(screen.queryByRole("button", { name: /to validate/ })).toBeNull();
  });

  it("says who a pending validation waits on, and since when", () => {
    const asked = "2026-06-04T19:05:00Z";
    showThread({ validation_state: "pending", permissions: { request_validation: true } }, [
      { id: "e1", thread_id: "t1", event_type: "validation_request", author_id: "o1", author_email: "owner@example.com", created_at: asked },
    ]);
    const time = new Date(asked).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    expect(screen.getByTestId("validation-waiting")).toHaveTextContent(
      `Waiting for sme@example.com to validate, asked at ${time}. It is in their Waiting on you list.`,
    );
    expect(screen.queryByRole("button", { name: /to validate/ })).toBeNull();
  });

  it("lets someone on the General feedback list change a General thread's status, and says why", () => {
    showThread({ target_type: "standalone", asset_id: undefined, status: "open", permissions: { change_status: true } });
    expect(screen.getByTestId("general-list-note")).toHaveTextContent(
      "You are on the General feedback list, so you can change its status.",
    );
    expect(screen.getByRole("button", { name: "Status: Open" })).toBeInTheDocument();
  });

  it("gives no status control to someone the thread does not allow it", () => {
    showThread({ target_type: "standalone", asset_id: undefined, status: "open", permissions: { change_status: false } });
    expect(screen.queryByTestId("general-list-note")).toBeNull();
    expect(screen.queryByRole("button", { name: "Status: Open" })).toBeNull();
  });

  it("says after a status change who is told and when", () => {
    const update = vi.fn();
    mockUseUpdateThread.mockReturnValue({ mutate: update, isPending: false } as never);
    showThread({ status: "open", author_email: "ann@example.com", permissions: { change_status: true } });
    fireEvent.keyDown(screen.getByRole("button", { name: "Status: Open" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: /Resolved/ }));
    expect(update).toHaveBeenCalledWith({ id: "t1", status: "resolved" }, expect.anything());
    const at = "2026-06-04T19:20:00Z";
    const opts = update.mock.calls[0]?.[1] as { onSuccess: (r: unknown) => void };
    act(() => opts.onSuccess({ status_notice: { author: true, others: 2, at } }));
    const time = new Date(at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    expect(screen.getByText(`Resolved. ann@example.com and 2 other people in this thread are told at ${time}.`)).toBeInTheDocument();
  });
});

describe("ThreadDetail of a discussion that is only read (#3575)", () => {
  const comment = { id: "e1", thread_id: "t1", event_type: "comment", author_email: "viewer@example.com", body: "The vendor said no.", created_at: "2026-06-04T18:45:00Z" };
  const show = (readOnly: boolean) => {
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);
    mockUseThread.mockReturnValue({
      data: baseThread({ author_email: "viewer@example.com", permissions: { change_status: true, request_validation: true }, validation_state: "pending" }),
    } as never);
    mockUseThreadEvents.mockReturnValue({ data: [comment], isLoading: false } as never);
    render(<ThreadDetail threadId="t1" canModerate readOnly={readOnly} onBack={vi.fn()} onDeleted={vi.fn()} />);
    return screen.queryAllByRole("button").map((b) => b.getAttribute("aria-label") ?? b.textContent ?? "");
  };

  it("offers its author no reply, edit, status change or validation", () => {
    expect(show(false).join(" ")).toMatch(/Edit.*Delete/);
    expect(screen.getAllByRole("textbox").length).toBeGreaterThan(0);
    cleanup();
    const buttons = show(true);
    expect(screen.getByText("The vendor said no.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(buttons).toEqual(["Back to list"]);
  });
});
