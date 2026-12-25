import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { PanelRow } from "./PanelRow";

const scrolled: string[] = [];
const before = HTMLElement.prototype.scrollIntoView;

afterEach(() => {
  scrolled.length = 0;
  HTMLElement.prototype.scrollIntoView = before;
});

describe("a line of the panel", () => {
  const rows = (here: string) => (
    <>
      {["Dashboard", "Prompts", "Automations"].map((label) => <PanelRow key={label} label={label} here={label === here} onClick={vi.fn()} />)}
    </>
  );

  it("comes into view when it is the page the person is on, and only then", () => {
    HTMLElement.prototype.scrollIntoView = function (this: HTMLElement) { scrolled.push(this.textContent ?? ""); };
    const { rerender } = render(rows("Prompts"));
    expect(scrolled).toEqual(["Prompts"]);
    expect(screen.getByRole("button", { name: "Prompts" })).toHaveAttribute("aria-current", "page");
    // Drawing the panel again leaves it where the person has scrolled it.
    rerender(rows("Prompts"));
    expect(scrolled).toEqual(["Prompts"]);
    rerender(rows("Automations"));
    expect(scrolled).toEqual(["Prompts", "Automations"]);
  });
});
