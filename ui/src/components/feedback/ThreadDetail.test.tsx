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
import { Toasts } from "@/components/ui/toast";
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
  it("says where in Knowledge a thread ended up", () => {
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

    expect(screen.getByText("Added to Knowledge")).toBeInTheDocument();
    expect(screen.getByText("It was added to hive.sales.churn.")).toBeInTheDocument();
  });

  it("says nothing of Knowledge for a thread without an insight", () => {
    mockUseThread.mockReturnValue({ data: baseThread() } as never);
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.queryByText(/Knowledge/)).not.toBeInTheDocument();
  });

  it("notes when a linked insight has produced no changes yet", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ insight_id: "ins_xyz" }) } as never);
    mockUseThreadChain.mockReturnValue({
      data: { thread_id: "t1", insight_id: "ins_xyz", changesets: [] },
      isLoading: false,
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);

    expect(screen.getByText("Sent to Knowledge")).toBeInTheDocument();
    expect(screen.getByText(/A reviewer has to accept the insight before assistants use it\. The decision appears here\./)).toBeInTheDocument();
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

    expect(screen.getByText("Is this fixed?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Yes, fixed" }));
    expect(respond).toHaveBeenCalledWith({ threadId: "t1", result: "validated", reason: undefined });
    fireEvent.click(screen.getByRole("button", { name: "No, not fixed" }));
    fireEvent.change(screen.getByRole("textbox", { name: /Description/ }), { target: { value: "It is off by one." } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(respond).toHaveBeenLastCalledWith({ threadId: "t1", result: "disputed", reason: "It is off by one." });
  });

  it("hides the control when the viewer is not the author", () => {
    mockUseRespondValidation.mockReturnValue({ mutate: vi.fn(), isPending: false, isError: false } as never);
    mockUseThreadChain.mockReturnValue({ data: undefined, isLoading: false } as never);
    mockUseThread.mockReturnValue({
      data: baseThread({ author_email: "someone-else@example.com", validation_state: "pending" }),
    } as never);

    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    expect(screen.queryByText("Is this fixed?")).not.toBeInTheDocument();
  });
});

// #2705: the messages and what comes of them scroll as one surface, over a
// reply box of one line, on a sheet and beside the page.
describe("ThreadDetail, one surface that scrolls", () => {
  it("scrolls the conversation over a reply box of one line", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ status: "open" }) } as never);
    const sheet = { size: "default" as const, setSize: vi.fn() };
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} sheet={sheet} onClose={() => {}} />);
    const scroll = screen.getByTestId("thread-scroll");
    expect(scroll.className).toContain("overflow-auto");
    expect(scroll.contains(screen.getByTestId("thread-timeline"))).toBe(true);
    expect(screen.getByTestId("thread-timeline").className).not.toContain("overflow-auto");
    expect(scroll.contains(screen.getByLabelText("Reply"))).toBe(false);
    expect(screen.getByLabelText("Reply")).toHaveAttribute("rows", "1");
    expect(screen.queryByRole("toolbar")).toBeNull();
  });

  it("follows the messages with what came of the thread", () => {
    mockUseThread.mockReturnValue({ data: baseThread({ insight_id: "ins_1" }) } as never);
    mockUseThreadChain.mockReturnValue({ data: { thread_id: "t1", insight_id: "ins_1", changesets: [] }, isLoading: false } as never);
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    const after = screen.getByText("Sent to Knowledge").compareDocumentPosition(screen.getByTestId("thread-timeline"));
    expect(after & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
  });

  it("keeps the way back when a thread could not be loaded", () => {
    const refetch = vi.fn();
    mockUseThread.mockReturnValue({ data: undefined, isError: true, isFetching: false, status: "error", error: new Error("no"), refetch } as never);
    render(<ThreadDetail threadId="t1" canModerate={false} onBack={() => {}} onDeleted={() => {}} />);
    expect(screen.getByRole("button", { name: "Back to list" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(refetch).toHaveBeenCalled();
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

  const openMore = () => fireEvent.pointerDown(screen.getByRole("button", { name: "More actions for this thread" }), { button: 0, ctrlKey: false, pointerType: "mouse" });

  it("asks the author to validate, and shows a refusal in the server's words", () => {
    const ask = vi.fn();
    mockUseRequestValidation.mockReturnValue({ mutate: ask, isPending: false, error: null } as never);
    showThread({ permissions: { request_validation: true } });
    openMore();
    expect(screen.getByText("sme@example.com will be notified")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: /Request confirmation/ }));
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
    showThread({ author_email: "viewer@example.com", permissions: { request_validation: false } });
    openMore();
    expect(screen.getByRole("menuitem", { name: /Copy link/ })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /Request confirmation/ })).toBeNull();
  });

  it("says who a pending validation waits on, and since when", () => {
    const asked = "2026-06-04T19:05:00Z";
    showThread({ validation_state: "pending", permissions: { request_validation: true } }, [
      { id: "e1", thread_id: "t1", event_type: "validation_request", author_id: "o1", author_email: "owner@example.com", created_at: asked },
    ]);
    expect(screen.getByTestId("validation-waiting")).toHaveTextContent(
      "Waiting for sme@example.com to confirm that it is resolved.",
    );
    const line = screen.getByTestId("timeline-line-e1");
    expect(line).toHaveTextContent("owner@example.com asked for confirmation of the fix");
    expect(line.querySelector("time")).toHaveAttribute("datetime", "2026-06-04T19:05:00.000Z");
    expect(screen.queryByRole("button", { name: "More actions for this thread" })).toBeNull();
  });

  it("lets someone on the General feedback list change a General thread's status, and says why", () => {
    showThread({ target_type: "standalone", asset_id: undefined, status: "open", permissions: { change_status: true } });
    expect(screen.getByTestId("general-list-note")).toHaveTextContent(
      "You manage general feedback, so you can change the status.",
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
    render(<Toasts />);
    act(() => opts.onSuccess({ status_notice: { author: true, others: 2, at } }));
    const time = new Date(at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    expect(screen.getByText(`Set to Resolved. ann@example.com and 2 other people will be notified at ${time} unless you undo it.`)).toBeInTheDocument();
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
    expect(show(false)).toContain("More actions for your message");
    expect(screen.getAllByRole("textbox").length).toBeGreaterThan(0);
    cleanup();
    const buttons = show(true);
    expect(screen.getByText("The vendor said no.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(buttons.filter((b) => !/^(Jun|\d)/.test(b))).toEqual(["Back to list"]);
  });
});
