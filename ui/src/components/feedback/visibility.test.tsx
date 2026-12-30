import { describe, it, expect, vi, afterEach } from "vitest";
import { screen, fireEvent, cleanup } from "@testing-library/react";

import { renderWithQuery as render } from "@/test/serve";

const { mutate } = vi.hoisted(() => ({ mutate: vi.fn() }));
vi.mock("@/api/portal/hooks", () => ({
  useCreateThread: () => ({ mutate, isPending: false, isError: false }),
  useDirectoryNames: () => ({}),
}));
vi.mock("./MentionTextarea", () => ({
  LONGEST_MESSAGE: 2000,
  useWorkRefs: () => undefined,
  MentionTextarea: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Message" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}));

import { useAuthStore } from "@/stores/auth";
import { NewThreadForm } from "./NewThreadForm";
import { ThreadList } from "./ThreadList";

afterEach(() => {
  cleanup();
  mutate.mockReset();
  localStorage.clear();
});

function open() {
  render(
    <NewThreadForm target={{ type: "asset", id: "a1" }} availableAnchor={null} onCreated={vi.fn()} onCancel={vi.fn()} />,
  );
  fireEvent.change(screen.getByRole("textbox", { name: "Message" }), { target: { value: "note" } });
}

describe("thread visibility (#2227)", () => {
  it("opens a thread for people here by default, and for visitors when chosen", () => {
    useAuthStore.setState({ user: { user_id: "u1", roles: [], is_admin: false } });
    open();
    expect(screen.getByText("Visible to people with access.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "More options" }));
    expect(screen.getByRole("radio", { name: "People with access" })).toBeChecked();
    fireEvent.click(screen.getByRole("radio", { name: "People with access and visitors with a link" }));
    fireEvent.submit(screen.getByRole("textbox", { name: "Message" }).closest("form")!);
    expect(mutate.mock.calls[0]![0]).toMatchObject({ visibility: "shared", body: "note" });
  });

  it("offers an external person no choice", () => {
    useAuthStore.setState({ user: { user_id: "ext:a1", roles: [], is_admin: false, portal: { external: true } } });
    open();
    expect(screen.queryByRole("button", { name: "More options" })).not.toBeInTheDocument();
    expect(screen.getByText("Visible to the owner and anyone with this link.")).toBeInTheDocument();
    fireEvent.submit(screen.getByRole("textbox", { name: "Message" }).closest("form")!);
    expect(mutate.mock.calls[0]![0]).not.toHaveProperty("visibility");
  });

  it("says in the list which threads visitors can see", () => {
    const row = (id: string, visibility: string) => ({ id, kind: "comment", status: "open", visibility, author_email: `${id}@example.com`, event_count: 1, last_event_at: "2026-06-04T13:00:00Z", first_message: id });
    render(<ThreadList isLoading={false} onSelect={vi.fn()} threads={[row("in", "internal"), row("out", "shared")] as never} />);
    expect(screen.getAllByText(/visible to visitors/)).toHaveLength(1);
    expect(screen.getByRole("button", { name: /out@example\.com · visible to visitors/ })).toBeInTheDocument();
  });
});
