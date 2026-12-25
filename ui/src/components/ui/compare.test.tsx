import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { CompareText } from "./compare";

afterEach(cleanup);

it("marks what was added and removed in a text, and explains the marks", () => {
  render(<CompareText label="What changed" before="Weeks start on Sunday." after="Weeks start on Monday." />);
  expect(screen.getByText(/was added/)).toHaveTextContent("Underlined was added, struck out was removed.");
  expect(screen.getByRole("region", { name: "What changed" })).toHaveTextContent("Weeks start on Removed: SundayAdded: Monday.");
});

it("says when nothing changed", () => {
  render(<CompareText label="What changed" before="Same" after="Same" />);
  expect(screen.getByText("The text is the same.")).toBeInTheDocument();
});
