import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { RowProjects } from "./RowProjects";

vi.mock("./AddToProjectDialog", () => ({
  AddToProjectDialog: () => <button type="button">Inside the dialog</button>,
}));

// A row's projects sit inside a row that opens on a click (#2990, #2587): a
// tag, Add to project and the dialog keep their clicks; anywhere else the row
// opens as before.
function inRow(refs: Parameters<typeof RowProjects>[0]["refs"], offerAdd = false) {
  const open = vi.fn();
  const navigate = vi.fn();
  const { container } = render(
    <div data-testid="row" onClick={open}>
      <RowProjects kind="site" id="docs" name="docs" refs={refs} onNavigate={navigate} inline offerAdd={offerAdd} />
    </div>,
  );
  return { open, navigate, container };
}

describe("RowProjects", () => {
  it("shows nothing until the row's projects are known", () => {
    const { container } = inRow(undefined);
    expect(container.querySelector("[data-testid=row]")!.textContent).toBe("");
  });

  it("offers Add to project only where the list asks for it", () => {
    inRow([]);
    expect(screen.queryByRole("button", { name: "Add to project" })).toBeNull();
  });

  it("lets a click beside its controls open the row", () => {
    const { open, container } = inRow([], true);
    fireEvent.click(container.querySelector("[data-testid=row] > span")!);
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("keeps Add to project and its dialog from opening the row", () => {
    const { open } = inRow([], true);
    fireEvent.click(screen.getByRole("button", { name: "Add to project" }));
    fireEvent.click(screen.getByRole("button", { name: "Inside the dialog" }));
    expect(open).not.toHaveBeenCalled();
  });

  it("opens a project from its tag without opening the row", () => {
    const { open, navigate } = inRow([{ id: "prj_web", name: "Website" }]);
    fireEvent.click(screen.getByRole("button", { name: "Website" }));
    expect(navigate).toHaveBeenCalledWith("/projects/prj_web");
    expect(open).not.toHaveBeenCalled();
  });
});
