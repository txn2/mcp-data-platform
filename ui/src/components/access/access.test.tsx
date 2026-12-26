import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import type { AccessRequest } from "@/api/portal/hooks";

// The owner's list of requests to answer (#2090). Asking is in ItemNoAccess.test.

const state = vi.hoisted(() => ({
  list: { data: { requests: [] as AccessRequest[] } },
  decide: { mutateAsync: vi.fn(async (_: unknown): Promise<{ undo?: () => Promise<unknown> }> => ({})) },
}));

vi.mock("@/api/portal/hooks", () => ({
  useAccessRequests: () => state.list,
  useDecideAccessRequest: () => state.decide,
}));

import { Toasts } from "@/components/ui/toast";
import { AccessRequestsList } from "./AccessRequestsList";

const pending: AccessRequest = {
  id: "ar-1",
  target_type: "asset",
  target_id: "a1",
  requester_email: "priya@example.com",
  owner_email: "alice@example.com",
  message: "For the quarterly review.",
  status: "pending",
  created_at: "2026-10-20T15:04:00Z",
  expires_at: "2026-11-03T15:04:00Z",
  target_name: "Q4 Revenue Dashboard",
};

beforeEach(() => {
  state.list = { data: { requests: [] } };
  state.decide = { mutateAsync: vi.fn(async (_: unknown): Promise<{ undo?: () => Promise<unknown> }> => ({})) };
});

describe("AccessRequestsList", () => {
  it("renders nothing when no request waits", () => {
    const { container } = render(<AccessRequestsList />);
    expect(container).toBeEmptyDOMElement();
  });

  it("lists each request with the item's name and message", () => {
    state.list.data = { requests: [pending] };
    render(<AccessRequestsList />);
    expect(screen.getByText("priya@example.com")).toBeInTheDocument();
    expect(screen.getByText(/Q4 Revenue Dashboard/)).toBeInTheDocument();
    expect(screen.getByText("For the quarterly review.")).toBeInTheDocument();
  });

  // One request for each answer: an answered one is gone from the list, and
  // while its answer is saved the other buttons are off.
  it.each([
    ["Allow viewing", "viewer", "priya@example.com can now view it and was notified"],
    ["Allow editing", "editor", "priya@example.com can now edit it and was notified"],
  ])("answers in one step: %s", async (name, decision, said) => {
    state.list.data = { requests: [pending] };
    render(<><AccessRequestsList /><Toasts /></>);
    fireEvent.click(screen.getByRole("button", { name }));
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(state.decide.mutateAsync).toHaveBeenLastCalledWith({ id: "ar-1", decision });
  });

  it("declines with a reason, and takes it back", async () => {
    const undo = vi.fn(async () => undefined);
    state.list.data = { requests: [pending] };
    state.decide.mutateAsync.mockResolvedValueOnce({ undo });
    render(<><AccessRequestsList /><Toasts /></>);
    fireEvent.click(screen.getByRole("button", { name: "Decline…" }));
    fireEvent.change(screen.getByLabelText(/Reason/), { target: { value: "Only for finance." } });
    fireEvent.click(screen.getByRole("button", { name: "Decline" }));
    expect(await screen.findByText("Declined. priya@example.com was notified")).toBeInTheDocument();
    expect(state.decide.mutateAsync).toHaveBeenLastCalledWith({ id: "ar-1", decision: "decline", reason: "Only for finance." });
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(undo).toHaveBeenCalled();
    expect(await screen.findByText("The request is open again")).toBeInTheDocument();
  });

  it("only offers to decline once the item is deleted", () => {
    state.list.data = { requests: [{ ...pending, gone: true }] };
    render(<AccessRequestsList />);
    expect(screen.getByRole("button", { name: "Decline…" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Allow viewing/ })).not.toBeInTheDocument();
  });

  it("offers to open a site, not to edit it", () => {
    state.list.data = { requests: [{ ...pending, target_type: "site", target_id: "site_1", environment: "prod", target_name: "news" }] };
    render(<AccessRequestsList />);
    expect(document.body).toHaveTextContent("news");
    expect(document.body).toHaveTextContent("Site, ");
    expect(screen.getByRole("button", { name: "Allow viewing" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow editing" })).not.toBeInTheDocument();
  });

  it("says that an answer was not saved, and why", async () => {
    state.list.data = { requests: [pending] };
    state.decide.mutateAsync.mockRejectedValueOnce(new Error("The request has ended."));
    render(<AccessRequestsList />);
    fireEvent.click(screen.getByRole("button", { name: "Allow viewing" }));
    expect(await screen.findByText(/The request has ended\. The request is still open\./)).toBeInTheDocument();
  });

  it("leaves the item's name out of one item's list", () => {
    state.list.data = { requests: [pending] };
    render(<AccessRequestsList target={{ type: "asset", id: "a1" }} />);
    expect(screen.queryByText(/Q4 Revenue Dashboard/)).not.toBeInTheDocument();
  });
});
