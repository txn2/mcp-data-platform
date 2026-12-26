import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ExpandedView } from "./expanded-view";

describe("ExpandedView (#2390)", () => {
  it("leaves the layout alone when not expanded", () => {
    render(
      <ExpandedView expanded={false} title="Q3 report" onClose={vi.fn()}>
        <iframe title="doc" />
      </ExpandedView>,
    );
    expect(screen.getByTestId("expanded-view")).toHaveClass("contents");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
  });

  it("fills the viewport inside its safe area, names the content and closes", () => {
    const onClose = vi.fn();
    const { rerender } = render(
      <ExpandedView expanded={false} title="Q3 report" onClose={onClose}>
        <iframe title="doc" />
      </ExpandedView>,
    );
    const frame = screen.getByTitle("doc");
    rerender(
      <ExpandedView expanded title="Q3 report" onClose={onClose}>
        <iframe title="doc" />
      </ExpandedView>,
    );
    expect(screen.getByTitle("doc")).toBe(frame);
    const dialog = screen.getByRole("dialog", { name: "Q3 report" });
    expect(dialog.className).toContain("fixed inset-0");
    expect(dialog.className).toContain("env(safe-area-inset-bottom)");
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("gives the cursor back to what opened it", () => {
    const at = (expanded: boolean) => (
      <>
        <button type="button">Expand</button>
        <ExpandedView expanded={expanded} title="Q3 report" onClose={vi.fn()}><p>Sales</p></ExpandedView>
      </>
    );
    const { rerender } = render(at(false));
    const opener = screen.getByRole("button", { name: "Expand" });
    opener.focus();
    rerender(at(true));
    expect(screen.getByRole("button", { name: "Close" })).toHaveFocus();
    rerender(at(false));
    expect(opener).toHaveFocus();
  });
});
