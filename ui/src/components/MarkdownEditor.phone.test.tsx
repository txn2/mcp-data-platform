import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MarkdownEditor } from "./MarkdownEditor";

function setWidth(w: number) {
  Object.defineProperty(window, "innerWidth", { configurable: true, value: w });
}

// #2463: two panes side by side on a phone were a word a line each, so there
// the editor offers the source or the preview, the source first.
describe("MarkdownEditor at a phone's width", () => {
  afterEach(() => setWidth(1024));

  it("offers no split view on a phone", () => {
    setWidth(375);
    render(<MarkdownEditor label="Description" value="# Hello" onChange={() => {}} />);
    expect(screen.getByRole("radio", { name: "Write" })).toBeChecked();
    expect(screen.queryByRole("radio", { name: "Side by side" })).not.toBeInTheDocument();
    expect(screen.queryByText("Hello", { selector: "h1" })).not.toBeInTheDocument();
  });

  it("offers it on a wider screen, where it is a choice and not how it opens", () => {
    setWidth(1280);
    render(<MarkdownEditor label="Description" value="# Hello" onChange={() => {}} />);
    expect(screen.getByRole("radio", { name: "Write" })).toBeChecked();
    expect(screen.queryByText("Hello", { selector: "h1" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: "Side by side" }));
    expect(screen.getByText("Hello", { selector: "h1" })).toBeInTheDocument();
  });
});
