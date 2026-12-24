import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { PromptDialog, type PromptDialogProps } from "./PromptDialog";

function draw(props: Partial<PromptDialogProps> = {}) {
  const onConfirm = vi.fn();
  const onOpenChange = vi.fn();
  const all = (more: Partial<PromptDialogProps> = {}) => (
    <PromptDialog open title="Rename collection" fields={[{ name: "name", label: "Name", required: true, max: 20, defaultValue: "Store reports" }]} confirmLabel="Rename" onOpenChange={onOpenChange} onConfirm={onConfirm} {...props} {...more} />
  );
  const { rerender } = render(all());
  return { onConfirm, onOpenChange, again: (more?: Partial<PromptDialogProps>) => rerender(all(more)) };
}
const type = (value: string) => fireEvent.change(screen.getByLabelText("Name"), { target: { value } });
const send = () => fireEvent.click(screen.getByRole("button", { name: /^(Rename|Try again)$/ }));

describe("PromptDialog", () => {
  it("sends what was typed", async () => {
    const { onConfirm } = draw();
    type("Weekly");
    send();
    await waitFor(() => expect(onConfirm).toHaveBeenCalledWith({ name: "Weekly" }));
  });

  it("says what is wrong and sends nothing when the name is empty or too long", () => {
    const { onConfirm } = draw();
    type("");
    send();
    expect(screen.getByRole("alert")).toHaveTextContent("Type a name.");
    type("a".repeat(23));
    send();
    expect(screen.getByRole("alert")).toHaveTextContent("Take out 3.");
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it("keeps what was typed when the page draws again", () => {
    const { again } = draw();
    type("Weekly");
    again({ fields: [{ name: "name", label: "Name", required: true, defaultValue: "Store reports" }] });
    expect(screen.getByLabelText("Name")).toHaveValue("Weekly");
  });

  it("asks before throwing away what was typed", () => {
    const { onOpenChange } = draw();
    type("Weekly");
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.getByRole("alertdialog", { name: "Throw away what you typed?" })).toBeInTheDocument();
    expect(onOpenChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Throw away" }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("stays open with the text when saving is refused", async () => {
    draw({ onConfirm: vi.fn().mockRejectedValue(new Error("The connection dropped.")) });
    type("Weekly");
    send();
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("The connection dropped.");
    expect(screen.getByLabelText("Name")).toHaveValue("Weekly");
  });
});
