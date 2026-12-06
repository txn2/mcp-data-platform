import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";

vi.mock("@/api/portal/hooks", () => ({ useSignoff: vi.fn() }));

import { SignoffBadge, signoffNote, signoffTargetOf } from "./SignoffBadge";
import { useSignoff } from "@/api/portal/hooks";

const mockUseSignoff = vi.mocked(useSignoff);

describe("SignoffBadge (#603, #2908)", () => {
  it("reads Signed off by N of M, and says who it counts", () => {
    mockUseSignoff.mockReturnValue({ data: { signed_off: 2, stakeholders: 5 } } as never);
    render(<SignoffBadge targetType="assets" id="a1" withNote />);
    expect(screen.getByText(/Signed off by 2 of 5/)).toBeInTheDocument();
    expect(screen.getByText("The owner and the 4 people it is shared with. An Approval counts once per person.")).toBeInTheDocument();
  });

  it("shows no badge on an item shared with nobody", () => {
    mockUseSignoff.mockReturnValue({ data: { signed_off: 0, stakeholders: 1 } } as never);
    const { container } = render(<SignoffBadge targetType="assets" id="a1" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing until the summary loads", () => {
    mockUseSignoff.mockReturnValue({ data: undefined } as never);
    const { container } = render(<SignoffBadge targetType="collections" id="c1" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("names one other person in the singular", () => {
    expect(signoffNote(2)).toBe("The owner and the person it is shared with. An Approval counts once per person.");
  });

  it("has a sign-off route for assets and collections only", () => {
    expect(signoffTargetOf("asset", "a1")).toEqual({ targetType: "assets", id: "a1" });
    expect(signoffTargetOf("collection", "c1")).toEqual({ targetType: "collections", id: "c1" });
    expect(signoffTargetOf("prompt", "p1")).toBeNull();
    expect(signoffTargetOf("asset", undefined)).toBeNull();
  });
});
