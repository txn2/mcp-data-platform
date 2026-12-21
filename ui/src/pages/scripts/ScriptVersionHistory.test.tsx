import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { ScriptVersionHistory } from "./ScriptVersionHistory";

const together = vi.hoisted(() => ({
  scripts: [
    { id: "s1", name: "orders-rollup", version: 3 },
    { id: "s2", name: "orders-export", version: 5 },
  ],
  others: 0,
}));

vi.mock("@/api/portal/hooks/scripts", () => ({
  usePortalScriptVersions: () => ({
    isLoading: false,
    error: null,
    data: {
      data: [
        {
          id: "v3", script_id: "s1", version: 3, source: "x = 3\n", status: "applied", author: "a", created_at: "", by_agent: true,
          change_summary: "Reads the new table.", saved_together: together,
        },
        { id: "v2", script_id: "s1", version: 2, source: "x = 2\n", status: "superseded", author: "a", created_at: "" },
      ],
      total: 2,
    },
  }),
}));
vi.mock("@/api/portal/hooks/scriptRuns", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/scriptRuns")>()),
  useScriptRuns: () => ({ data: undefined }),
  useRecentScriptRuns: () => ({ data: undefined }),
}));
vi.mock("@/api/portal/hooks/scriptFlow", () => ({
  useScriptFlow: () => ({ isLoading: true }),
  useScriptRunFlow: () => ({ isLoading: false }),
}));

afterEach(cleanup);

const contract = { id: "s1", name: "s", version: 3 } as ScriptContract;

describe("ScriptVersionHistory: comparing (#1908)", () => {
  it("offers each older version a comparison with the version that runs", () => {
    render(<ScriptVersionHistory scriptId="s1" contract={contract} />);
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));
    const compare = screen.getAllByRole("button", { name: /^Compare with/ });
    expect(compare).toHaveLength(1);
    expect(compare[0]).toHaveTextContent("Compare with v3");

    fireEvent.click(compare[0]!);
    expect(screen.getByTestId("version-compare")).toHaveTextContent("v2 → v3");
    // The compare control does not also open or close the version's source.
    expect(screen.queryByText("x = 2")).not.toBeInTheDocument();
    fireEvent.click(compare[0]!);
    expect(screen.queryByTestId("version-compare")).not.toBeInTheDocument();
  });
});

describe("ScriptVersionHistory: one change across several automations (#3200)", () => {
  it("lists the others with their versions and opens them", () => {
    together.others = 0;
    const open = vi.fn();
    render(<ScriptVersionHistory scriptId="s1" contract={contract} onOpenScript={open} />);
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));

    const line = screen.getByTestId("saved-together");
    expect(line).toHaveTextContent("One change across 2 automations: orders-rollup v3, orders-export v5");
    expect(screen.queryByRole("button", { name: "orders-rollup" })).not.toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole("button", { name: "orders-export" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("button", { name: "orders-export" }));
    expect(open).toHaveBeenCalledExactlyOnceWith("s2");
    // The link does not also open the version's source.
    expect(screen.queryByText("x = 3")).not.toBeInTheDocument();
    expect(screen.getByText(/written by the agent of a on/)).toBeInTheDocument();
    expect(screen.getByText(/written by a on/)).toBeInTheDocument();
  });

  it.each([
    [1, "One change across 3 automations: orders-rollup v3, orders-export v5, and 1 other"],
    [2, "One change across 4 automations: orders-rollup v3, orders-export v5, and 2 others"],
  ])("counts %i the reader cannot open", (others, text) => {
    together.others = others;
    render(<ScriptVersionHistory scriptId="s1" contract={contract} />);
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));
    expect(screen.getByTestId("saved-together").textContent).toBe(text);
    expect(screen.queryByRole("button", { name: "orders-export" })).not.toBeInTheDocument();
  });
});
