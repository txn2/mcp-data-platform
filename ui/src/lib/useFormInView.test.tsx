import { useRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { useFormInView } from "./useFormInView";

// Harness is a card whose Add button opens a form in place, as the settings
// cards do (#3110). hideButton hides the button while the form is open.
function Harness({ hideButton = false, scroll }: { hideButton?: boolean; scroll?: boolean }) {
  const [open, setOpen] = useState(false);
  const addRef = useRef<HTMLButtonElement>(null);
  const formRef = useFormInView(open, { returnTo: addRef, scroll });
  return (
    <div>
      <input aria-label="Elsewhere" />
      {!(hideButton && open) && (
        <button ref={addRef} onClick={() => setOpen(true)}>
          Add
        </button>
      )}
      {open && (
        <div ref={formRef} data-testid="form">
          <input aria-label="Hidden" type="hidden" />
          <input aria-label="Locked" disabled />
          <input aria-label="Label" />
          <button onClick={() => setOpen(false)}>Cancel</button>
        </div>
      )}
    </div>
  );
}

describe("useFormInView (#3110)", () => {
  afterEach(() => vi.restoreAllMocks());

  it("scrolls the form into view, focuses its first field, and Cancel returns focus to Add", () => {
    const scroll = vi.fn();
    vi.spyOn(HTMLElement.prototype, "scrollIntoView").mockImplementation(scroll);
    render(<Harness />);
    expect(document.activeElement).toBe(document.body);

    const add = screen.getByRole("button", { name: "Add" });
    add.focus();
    fireEvent.click(add);
    expect(scroll).toHaveBeenCalledWith({ behavior: "smooth", block: "start" });
    expect(screen.getByLabelText("Label")).toHaveFocus();

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByRole("button", { name: "Add" })).toHaveFocus();
  });

  it("returns focus to the Add button rendered again when the card hid it", () => {
    render(<Harness hideButton />);
    const add = screen.getByRole("button", { name: "Add" });
    add.focus();
    fireEvent.click(add);
    expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
    expect(screen.getByLabelText("Label")).toHaveFocus();

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByRole("button", { name: "Add" })).toHaveFocus();
  });

  it("leaves the page where it is for a form in a modal", () => {
    const scroll = vi.fn();
    vi.spyOn(HTMLElement.prototype, "scrollIntoView").mockImplementation(scroll);
    render(<Harness scroll={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(scroll).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Label")).toHaveFocus();
  });

  it("moves no focus when the page loads with the form closed", () => {
    render(<Harness />);
    const elsewhere = screen.getByLabelText("Elsewhere");
    elsewhere.focus();
    expect(elsewhere).toHaveFocus();
  });
});
