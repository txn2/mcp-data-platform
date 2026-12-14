import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { InsightPagesResponse } from "@/api/admin/types";

const state = vi.hoisted(() => ({
  result: {} as { data?: unknown; isError: boolean },
  asked: [] as string[],
}));
vi.mock("@/api/admin/hooks", () => ({
  useInsightPages: (id: string) => {
    state.asked.push(id);
    return state.result;
  },
}));

import { CandidatePages } from "./CandidatePages";

const answer: InsightPagesResponse = {
  candidate_pages: [
    { id: "kp_refunds", slug: "refunds", title: "How refunds work", score: 0.9, version: 7, size_bytes: 4198, section: "s1" },
    { id: "kp_desk", slug: "desk", title: "Front desk handbook", score: 0.7, version: 22, size_bytes: 38912, section: "s2" },
    { id: "kp_other", slug: "other", title: "Store hours", score: 0.6, version: 1, size_bytes: 90 },
  ],
  sections: [
    { key: "s1", page_id: "kp_refunds", heading: "## Refund period", text: "## Refund period\n\nA refund within 30 days.\n", size_bytes: 45, truncated: false },
    { key: "s2", page_id: "kp_desk", heading: "Desk > Money > Refunds", text: "### Refunds ###\nTake the booking number first", size_bytes: 9000, truncated: true },
  ],
};

beforeEach(() => {
  state.result = { data: answer, isError: false };
  state.asked = [];
});

describe("CandidatePages", () => {
  it("shows each page with its version, its size and the passage", () => {
    const onNavigate = vi.fn();
    render(<CandidatePages insightId="ins-1" onNavigate={onNavigate} />);
    expect(state.asked).toEqual(["ins-1"]);
    expect(screen.getByText("Pages this could change")).toBeInTheDocument();
    expect(screen.getByText("version 7 · 4.1 KB")).toBeInTheDocument();
    expect(screen.getByText("Refund period")).toBeInTheDocument();
    expect(screen.getByText("A refund within 30 days.")).toBeInTheDocument();
    expect(screen.queryByText(/## Refund/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "How refunds work" }));
    expect(onNavigate).toHaveBeenCalledWith("/knowledge/pages/kp_refunds");
  });

  it("says when a section goes on, and lists a page with no passage", () => {
    render(<CandidatePages insightId="ins-1" />);
    expect(screen.getAllByText("(section continues)")).toHaveLength(1);
    expect(screen.getByText("Refunds")).toBeInTheDocument();
    expect(screen.getByText("Take the booking number first…")).toBeInTheDocument();
    expect(screen.getByText("Store hours")).toBeInTheDocument();
  });

  it("says so when no page looks related, while it looks, and when it fails", () => {
    state.result = { data: { candidate_pages: [], sections: [] }, isError: false };
    const { rerender } = render(<CandidatePages insightId="a" />);
    expect(screen.getByText("No page looks related.")).toBeInTheDocument();
    state.result = { isError: false };
    rerender(<CandidatePages insightId="b" />);
    expect(screen.getByText("Looking for related pages…")).toBeInTheDocument();
    state.result = { isError: true };
    rerender(<CandidatePages insightId="c" />);
    expect(screen.getByText("The pages could not be read.")).toBeInTheDocument();
  });
});
