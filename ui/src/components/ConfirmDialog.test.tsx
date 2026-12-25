import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { ConfirmDialog } from "./ConfirmDialog";

function renderDialog(props: Partial<React.ComponentProps<typeof ConfirmDialog>> = {}) {
  const onConfirm = vi.fn();
  const onOpenChange = vi.fn();
  render(
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title="Delete the connection"
      onConfirm={onConfirm}
      {...props}
    />,
  );
  return { onConfirm, onOpenChange };
}

describe("ConfirmDialog", () => {
  it("offers no dismissal that bypasses the in-flight guard", () => {
    // Escape and an outside click are refused while a confirm is running, and
    // Cancel is disabled. A corner Close would be a fourth way out that none of
    // those guards cover, so the dialog asks for none.
    renderDialog({ loading: true });

    expect(screen.queryByRole("button", { name: /^close$/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /cancel/i })).toBeDisabled();
    expect(screen.getByRole("button", { name: /working/i })).toBeDisabled();
  });

  it("can be left while it is still worked out what the action does, and has the cursor", () => {
    const { onConfirm, onOpenChange } = renderDialog({ checking: true });

    expect(screen.getByRole("button", { name: /cancel/i })).toHaveFocus();
    expect(screen.getByRole("button", { name: /checking/i })).toBeDisabled();
    fireEvent.submit(screen.getByRole("button", { name: /checking/i }).closest("form")!);
    expect(onConfirm).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /cancel/i }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("runs the action and re-enables the dialog once it settles", async () => {
    const { onConfirm } = renderDialog();

    fireEvent.click(screen.getByRole("button", { name: /confirm/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /confirm/i })).toBeEnabled(),
    );
  });

  it("keeps the question open and says why a refused action did not run", async () => {
    const onConfirm = vi.fn().mockRejectedValue(new Error("The connection is still in use."));
    renderDialog({ onConfirm });

    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    const again = await screen.findByRole("button", { name: "Try again" });
    expect(screen.getByRole("alert")).toHaveTextContent(/still in use/i);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(again).toBeEnabled();
    expect(again).toHaveFocus();
  });

  it("shows the page's own reason before the one it caught", () => {
    renderDialog({ error: "Two applications still use it." });
    expect(screen.getByRole("alert")).toHaveTextContent("Two applications still use it.");
  });

  it("starts on the answer that changes nothing", () => {
    renderDialog();
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  });

  it("waits for the name before something is gone for good", async () => {
    const { onConfirm } = renderDialog({ typeName: true, name: "Store reports", confirmLabel: "Delete connection" });
    const box = screen.getByLabelText("To go on, type “Store reports”");
    expect(box).toHaveFocus();
    expect(screen.getByRole("button", { name: "Delete connection" })).toBeDisabled();
    fireEvent.change(box, { target: { value: "store reports" } });
    fireEvent.click(screen.getByRole("button", { name: "Delete connection" }));
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1));
  });

  it("lists the first five things it touches, and the rest when asked", () => {
    const items = Array.from({ length: 240 }, (_, i) => `Report ${i + 1}`);
    renderDialog({ affected: { label: "These stop working", items } });
    expect(screen.getAllByRole("listitem")).toHaveLength(5);
    fireEvent.click(screen.getByRole("button", { name: "Show all 240" }));
    expect(screen.getAllByRole("listitem")).toHaveLength(240);
    expect(screen.getByRole("list", { name: "These stop working" })).toHaveFocus();
  });

  it("offers no action when it cannot be done", () => {
    renderDialog({ blocked: true, description: "Two applications still read from it." });
    expect(screen.getAllByRole("button").map((b) => b.textContent)).toEqual(["Close"]);
  });

  it("scrolls the text of a long question and keeps its title and buttons in view", () => {
    renderDialog({ description: "This cannot be undone." });
    const body = document.querySelector("[data-slot='sheet-body']")!;
    expect(body).toHaveClass("overflow-y-auto");
    expect(body).toHaveTextContent("This cannot be undone.");
    expect(body.contains(screen.getByRole("heading", { name: "Delete the connection" }))).toBe(false);
    expect(body.contains(screen.getByRole("button", { name: "Confirm" }))).toBe(false);
  });
});
