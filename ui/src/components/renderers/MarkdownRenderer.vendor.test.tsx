import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MarkdownRenderer, imageAddress } from "./MarkdownRenderer";

const body = "Intro\n\n![flow](https://docs.vendor.example/flow.png?t=1)\n\n```mermaid\nflowchart LR\n  A --> B\n```\n";

describe("MarkdownRenderer vendor mode (#2880)", () => {
  it("loads no image and draws no diagram on a vendor page", () => {
    const { container } = render(<MarkdownRenderer content={body} vendor />);
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByText("docs.vendor.example/flow.png")).toBeInTheDocument();
    expect(screen.getByText(/A diagram on this page is not drawn here/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "See what it says" }));
    expect(screen.getByText(/flowchart LR/)).toBeInTheDocument();
  });

  it("shows an image on any other page", () => {
    const { container } = render(<MarkdownRenderer content={"![flow](https://docs.vendor.example/flow.png)"} />);
    expect(container.querySelector("img")).not.toBeNull();
  });

  it("names where an image would load from", () => {
    expect(imageAddress(undefined)).toBe("no address");
    expect(imageAddress("https://a.example/x.png?key=secret")).toBe("a.example/x.png");
  });
});
