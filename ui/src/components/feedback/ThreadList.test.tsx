import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ThreadWithMeta } from "@/api/portal/types";
import { ThreadList } from "./ThreadList";

vi.mock("@/api/portal/hooks", () => ({ useDirectoryNames: () => ({ "dana@example.com": "Dana Fox" }) }));

function thread(overrides: Partial<ThreadWithMeta> = {}): ThreadWithMeta {
  return {
    id: "t1",
    kind: "comment",
    target_type: "asset",
    asset_id: "a1",
    author_id: "sme@example.com",
    author_email: "sme@example.com",
    status: "open",
    requires_resolution: false,
    validation_state: "none",
    created_at: "2026-06-04T13:00:00Z",
    updated_at: "2026-06-04T13:00:00Z",
    event_count: 1,
    last_event_at: "2026-06-04T13:00:00Z",
    ...overrides,
  };
}

// The asset's feedback panel (#2513): a thread opened before titles were
// dropped keeps its title; every other thread is shown by the first line of
// its first message and its author.
describe("ThreadList", () => {
  it("shows a titled thread by its title and an untitled one by its first message", () => {
    render(
      <ThreadList
        isLoading={false}
        onSelect={vi.fn()}
        threads={[
          thread({ id: "t1", title: "We don't use that term", first_message: "We call these practitioners." }),
          thread({ id: "t2", first_message: "The totals are off by one.", author_email: "dana@example.com" }),
        ]}
      />,
    );
    expect(screen.getByText("We don't use that term")).toBeInTheDocument();
    expect(screen.queryByText("We call these practitioners.")).not.toBeInTheDocument();
    expect(screen.getByText("The totals are off by one.")).toBeInTheDocument();
    expect(screen.getByText("Dana Fox")).toBeInTheDocument();
    expect(screen.getByText("sme@example.com")).toBeInTheDocument();
    expect(screen.queryByText(/untitled/i)).not.toBeInTheDocument();
  });

  it("falls back to the kind when a thread has neither title nor message", () => {
    render(<ThreadList isLoading={false} onSelect={vi.fn()} threads={[thread({ kind: "rating" })]} />);
    // The kind badge and the heading line both read Rating.
    expect(screen.getAllByText("Rating")).toHaveLength(2);
  });

  const many = Array.from({ length: 27 }, (_x, i) => thread({ id: `m${i}`, first_message: `Point ${i}`, requires_resolution: i < 2 }));

  it("shows the open ones first, counts both, and finds by words", () => {
    render(<ThreadList isLoading={false} onSelect={vi.fn()} threads={[...many, thread({ id: "c", status: "wont_fix", first_message: "Settled" })]} />);
    expect(screen.getByLabelText("Open 27")).toBeChecked();
    expect(screen.getByText("2 must be resolved")).toBeInTheDocument();
    expect(screen.queryByText("Settled")).toBeNull();
    expect(screen.getAllByRole("listitem")).toHaveLength(20);
    fireEvent.click(screen.getByRole("button", { name: "Show 7 more" }));
    expect(screen.getAllByRole("listitem")).toHaveLength(27);
    fireEvent.click(screen.getByLabelText("Closed 1"));
    expect(screen.getByText("Settled")).toBeInTheDocument();
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "nowhere" } });
    expect(screen.getByRole("status")).toHaveTextContent("No results for “nowhere”.");
  });

  it("counts nothing while there are older threads it has not read", () => {
    render(<ThreadList isLoading={false} onSelect={vi.fn()} threads={many} hasMore />);
    expect(screen.getByLabelText("Open")).toBeChecked();
    expect(screen.queryByText(/must be resolved/)).toBeNull();
  });

  it("says what an owner and a reader can do when nothing has been said", () => {
    const add = vi.fn();
    const { rerender } = render(<ThreadList isLoading={false} onSelect={vi.fn()} threads={[]} owner onAdd={add} />);
    expect(screen.getByText(/Questions and comments appear here, and you are notified about new ones\./)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add feedback" }));
    expect(add).toHaveBeenCalled();
    rerender(<ThreadList isLoading={false} onSelect={vi.fn()} threads={[]} />);
    expect(screen.getByText(/Ask a question or leave a comment\. The owner is notified\./)).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
