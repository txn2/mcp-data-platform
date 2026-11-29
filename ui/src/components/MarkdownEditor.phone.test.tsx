import { afterEach, describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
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
    render(<MarkdownEditor value="# Hello" onChange={() => {}} />);
    expect(screen.queryByRole("radio", { name: "Split" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Split" })).not.toBeInTheDocument();
    expect(screen.queryByText("Hello", { selector: "h1" })).not.toBeInTheDocument();
  });

  it("opens split on a wider screen", () => {
    setWidth(1280);
    render(<MarkdownEditor value="# Hello" onChange={() => {}} />);
    expect(screen.getByText("Hello", { selector: "h1" })).toBeInTheDocument();
  });
});
