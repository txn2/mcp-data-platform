import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Pager } from "./Pager";

afterEach(cleanup);

describe("Pager", () => {
  it("says which ones these are, of how many", () => {
    render(<Pager page={2} perPage={20} total={45} onPage={vi.fn()} />);
    expect(screen.getByText(/^21.40 of 45$/)).toBeInTheDocument();
  });

  it("marks a total that stopped at a cap as a lower bound (#2272)", () => {
    const onPage = vi.fn();
    render(<Pager page={500} perPage={20} total={10000} atLeast onPage={onPage} />);
    expect(screen.getByText(/of more than 10,000$/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next page" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Previous page" }));
    expect(onPage).toHaveBeenCalledWith(499);
  });
});
