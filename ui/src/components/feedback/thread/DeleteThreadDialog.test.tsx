import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Thread, ThreadEvent } from "@/api/portal/types";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ThreadDetail } from "../ThreadDetail";
import { deleteThreadText } from "./DeleteThreadDialog";

const thread = (over: Partial<Thread> = {}) =>
  ({ id: "t1", kind: "question", target_type: "asset", asset_id: "a1", author_id: "u1", author_email: "sam@example.com", status: "open", requires_resolution: false, validation_state: "none", created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z", ...over }) as Thread;
const comment = (id: string, body: string, over: Partial<ThreadEvent> = {}) =>
  ({ id, thread_id: "t1", event_type: "comment", author_id: "u1", author_email: "sam@example.com", body, created_at: "2026-12-01T00:00:00Z", ...over }) as ThreadEvent;

describe("what the question says (#3550)", () => {
  const first = comment("e1", "The total is wrong for March");
  it("names the thread and counts its replies", () => {
    expect(deleteThreadText(thread(), [first, comment("e2", "a"), comment("e3", "b")])).toBe("“The total is wrong for March” and its 2 replies are deleted for everyone. This cannot be undone.");
    expect(deleteThreadText(thread({ title: "March totals" }), [first, comment("e2", "a"), comment("e3", "", { deleted_at: "2026-12-02T00:00:00Z" })])).toMatch(/^“March totals” and its 1 reply are deleted/);
    expect(deleteThreadText(thread(), [first])).toBe("“The total is wrong for March” is deleted for everyone. This cannot be undone.");
  });
  it("counts nothing it has not read, and shortens a long first message", () => {
    expect(deleteThreadText(thread(), undefined)).toMatch(/^This thread and its replies are deleted/);
    expect(deleteThreadText(thread(), [comment("e1", "x".repeat(200))])).toContain(`“${"x".repeat(80)}…”`);
  });
});

describe("deleting a thread (#3550)", () => {
  const chooseDelete = async () => {
    fireEvent.pointerDown(await screen.findByRole("button", { name: "More for this thread" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
  };
  let refuse = false;
  const deletes: string[] = [];
  beforeEach(() => {
    refuse = false;
    deletes.length = 0;
    signIn("sam@example.com", false);
    vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
      const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });
      if (init?.method === "DELETE") {
        deletes.push(input);
        return refuse ? json({ detail: "database down" }, 500) : json({ status: "deleted" });
      }
      if (input.endsWith("/threads/t1")) return json(thread());
      if (input.endsWith("/threads/t1/events")) return json({ data: [comment("e1", "The total is wrong for March")] });
      return json({});
    }));
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("deletes nothing on the first click or on Cancel, and deletes once it is agreed to", async () => {
    const onDeleted = vi.fn();
    renderWithQuery(<ThreadDetail threadId="t1" canModerate onBack={vi.fn()} onDeleted={onDeleted} />);
    await chooseDelete();
    const dialog = screen.getByRole("dialog", { name: "Delete this thread?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(deletes).toHaveLength(0);

    await chooseDelete();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete thread" }));
    await waitFor(() => expect(onDeleted).toHaveBeenCalled());
    expect(deletes).toHaveLength(1);
  });

  it("keeps the question open and says so when the server refuses", async () => {
    refuse = true;
    const onDeleted = vi.fn();
    renderWithQuery(<ThreadDetail threadId="t1" canModerate onBack={vi.fn()} onDeleted={onDeleted} />);
    await chooseDelete();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete thread" }));
    expect(await screen.findByText("The thread was not deleted. Try again.")).toBeInTheDocument();
    expect(onDeleted).not.toHaveBeenCalled();
  });
});
