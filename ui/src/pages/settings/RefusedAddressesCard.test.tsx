import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import * as hooks from "@/api/admin/hooks";
import { RefusedAddressesCard } from "./RefusedAddressesCard";

vi.mock("@/api/admin/hooks", () => ({ useSystemInfo: vi.fn() }));

function show(state: Record<string, unknown>) {
  vi.mocked(hooks.useSystemInfo).mockReturnValue({ isLoading: false, error: null, refetch: vi.fn(), ...state } as never);
  render(<RefusedAddressesCard />);
}

describe("RefusedAddressesCard", () => {
  it("lists each range and where the list is set, with nothing to edit", () => {
    show({ data: { egress_deny_cidrs: ["203.0.113.0/24", "2001:db8:40::/48"] } });
    expect(screen.getByText("Refused by this deployment (2)")).toBeInTheDocument();
    const rows = within(screen.getByRole("list", { name: "Refused ranges" })).getAllByRole("listitem");
    expect(rows.map((r) => r.textContent)).toEqual(["203.0.113.0/24", "2001:db8:40::/48"]);
    expect(screen.getByText("These win over every allow list.")).toBeInTheDocument();
    expect(screen.getByText("egress.deny_cidrs")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("says when no range is listed, and what is refused all the same", () => {
    show({ data: { egress_deny_cidrs: [] } });
    expect(screen.getByText("No ranges are listed.")).toBeInTheDocument();
    expect(screen.getByText("Always refused")).toBeInTheDocument();
    expect(screen.queryByText("These win over every allow list.")).toBeNull();
  });

  it("does not say that none is listed while the list is not read", () => {
    show({ data: undefined, error: new Error("not allowed") });
    expect(screen.getByText("not allowed")).toBeInTheDocument();
    expect(screen.queryByText("No ranges are listed.")).toBeNull();
  });
});
