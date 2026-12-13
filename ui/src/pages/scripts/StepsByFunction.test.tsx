import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import type { ScriptDryRun } from "@/api/portal/hooks/scripts";
import { DryRunReport } from "./ScriptDraftChecks";
import { StepsByFunction } from "./StepsByFunction";

afterEach(cleanup);

const rows = [
  { function: "slow", line: 3, calls: 1, steps: 1412880 },
  { function: "parse_row", file: "lib/csv.star", line: 9, calls: 5000, steps: 301200 },
  { function: "fast", line: 7, calls: 1, steps: 9410 },
];

function dryRun(over: Partial<ScriptDryRun> = {}): ScriptDryRun {
  return {
    run_id: "r1",
    status: "succeeded",
    message: "Draft run, nothing written",
    metrics: { steps: 1725610, duration_ms: 840, queries: 1, exports: 0 },
    outputs: [],
    writes: [],
    ...over,
  } as ScriptDryRun;
}

describe("steps by function (#3010)", () => {
  it("lists where a draft's steps went, most first, naming a library's file", () => {
    render(<DryRunReport result={dryRun({ steps_by_function: rows } as Partial<ScriptDryRun>)} />);

    const table = screen.getByTestId("steps-by-function");
    expect(table).toHaveTextContent("Steps by function (the 3 that spent the most)");
    const body = within(table).getAllByRole("row").slice(1);
    expect(body.map((r) => within(r).getAllByRole("cell")[0]!.textContent)).toEqual(["slow", "parse_row", "fast"]);
    expect(body[0]).toHaveTextContent("this script");
    expect(body[1]).toHaveTextContent("lib/csv.star");
    expect(body[1]).toHaveTextContent((5000).toLocaleString());
    expect(body[0]).toHaveTextContent((1412880).toLocaleString());
  });

  it("shows a run stopped at the step limit with the functions its error names", () => {
    const error = "The run used its 2,000,000 steps. Most went to slow (1,688,004 steps) and parse_row (lib/csv.star, 301,200).";
    render(
      <DryRunReport
        result={dryRun({ status: "failed", error, metrics: { steps: 2000000, duration_ms: 900, queries: 1, exports: 0 }, steps_by_function: rows } as Partial<ScriptDryRun>)}
      />,
    );

    expect(screen.getByText(error)).toBeInTheDocument();
    expect(screen.getByTestId("steps-by-function")).toBeInTheDocument();
  });

  it("draws nothing when the run reports no functions", () => {
    render(<DryRunReport result={dryRun()} />);
    expect(screen.queryByTestId("steps-by-function")).toBeNull();
    cleanup();
    render(<StepsByFunction rows={[]} />);
    expect(screen.queryByTestId("steps-by-function")).toBeNull();
  });

  it("says one when one function spent them all", () => {
    render(<StepsByFunction rows={[rows[0]!]} />);
    expect(screen.getByText("Steps by function (the one that spent the most)")).toBeInTheDocument();
  });
});
