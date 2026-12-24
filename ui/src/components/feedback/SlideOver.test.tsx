import { describe, it, expect, vi } from "vitest";
import { render, fireEvent, screen } from "@testing-library/react";
import { useDraft } from "./draftGuard";
import { SlideOver } from "./SlideOver";

const LOSE = { title: "Discard your message?", text: "It has not been posted." };
function Draft({ dirty }: { dirty: boolean }) {
  useDraft(dirty ? LOSE : null);
  return <textarea aria-label="Message" defaultValue="typed" />;
}

describe("SlideOver", () => {
  it("stays open on a press beside it and closes on Escape (#2468)", () => {
    const onClose = vi.fn();
    render(<SlideOver onClose={onClose}><Draft dirty={false} /></SlideOver>);
    expect(screen.getByLabelText("Message")).toHaveFocus();

    fireEvent.pointerDown(document.querySelector('[data-slot="dialog-overlay"]')!);
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("asks before losing what was typed", () => {
    const onClose = vi.fn();
    render(<SlideOver onClose={onClose}><Draft dirty /></SlideOver>);
    fireEvent.keyDown(screen.getByLabelText("Message"), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Keep writing" }));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByLabelText("Message"), { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: "Throw away" }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
