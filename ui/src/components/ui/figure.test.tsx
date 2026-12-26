import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { Breakdown } from "./chart-breakdown";
import { Capacity, Figure, Figures, Meter } from "./figure";

afterEach(cleanup);

it("says how much is used without the bar", () => {
  render(<Meter label="Memory" percent={91.4} tone="error" says="951 MB of 1 GB" />);
  const meter = screen.getByRole("meter", { name: "Memory" });
  expect(meter).toHaveAttribute("aria-valuenow", "91");
  expect(meter).toHaveAttribute("aria-valuetext", "951 MB of 1 GB");
});

it("stands four figures in a line, and six in two lines of three", () => {
  const figures = (n: number) => render(<Figures>{Array.from({ length: n }, (_, i) => <Figure key={i} label={`Number ${i}`} value={i} />)}</Figures>).container.firstElementChild!.className;
  expect(figures(8)).toContain("/4-1px");
  expect(figures(6)).toContain("/3-1px");
});

it("draws no more than all of it", () => {
  render(<Capacity title="Database" used={120} limit={100} over="New files are refused." />);
  expect(screen.getByRole("meter", { name: "Database" })).toHaveAttribute("aria-valuenow", "100");
});

it("leads from each row but the one that sums up the rest, and says what the rows count", () => {
  const onOpen = vi.fn();
  render(<Breakdown title="Tools" sub="Last 7 days" by={<p>By number of calls</p>} rows={[{ name: "Search", value: 40 }, { name: "9 other tools", value: 12, rest: true }]} none="Nothing was called." onOpen={onOpen} />);
  const chart = within(screen.getByRole("region", { name: "Tools" }));
  expect(chart.getByText("By number of calls")).toBeInTheDocument();
  expect(chart.getAllByRole("link")).toHaveLength(1);
  fireEvent.click(chart.getByRole("link", { name: /^Search/ }));
  expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ name: "Search" }));
  expect(chart.getByText("9 other tools")).toBeInTheDocument();
});
