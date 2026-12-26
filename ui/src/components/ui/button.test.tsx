import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Button } from "./button";

afterEach(cleanup);

describe("a button with a reason to be off", () => {
  it("is the same button when its reason comes and goes, and keeps the keyboard", () => {
    const press = vi.fn();
    const at = (reason?: string) => <Button reason={reason} onClick={press}>Save</Button>;
    const { rerender } = render(at());
    const button = screen.getByRole("button", { name: "Save" });
    button.focus();

    rerender(at("Try again in a moment."));
    expect(screen.getByRole("button", { name: "Save" })).toBe(button);
    expect(button).toHaveFocus();
    expect(button).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(button);
    expect(press).not.toHaveBeenCalled();

    rerender(at());
    expect(screen.getByRole("button", { name: "Save" })).toBe(button);
    expect(button).toHaveFocus();
    expect(button).not.toHaveAttribute("aria-describedby");
    fireEvent.click(button);
    expect(press).toHaveBeenCalledTimes(1);
  });
});
