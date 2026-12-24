import { useRef } from "react";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useScrollStop } from "./useScrollStop";

let tall = true;
beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(100);
  vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(() => (tall ? 300 : 100));
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); tall = true; });

function Box({ button = false }: { button?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  useScrollStop(box, "Content");
  return <div ref={box} data-testid="box"><p>Long text</p>{button && <button type="button">Approve</button>}</div>;
}

describe("a box that scrolls", () => {
  it("takes the cursor when nothing in it does", () => {
    render(<Box />);
    expect(screen.getByRole("group", { name: "Content" })).toHaveAttribute("tabindex", "0");
  });

  it("leaves the cursor to what is in it, also when that comes later", async () => {
    const { rerender } = render(<Box />);
    rerender(<Box button />);
    await waitFor(() => expect(screen.getByTestId("box")).not.toHaveAttribute("tabindex"));
    expect(screen.queryByRole("group")).toBeNull();
    rerender(<Box />);
    await waitFor(() => expect(screen.getByTestId("box")).toHaveAttribute("tabindex", "0"));
  });

  it("keeps the name and role of a landmark", () => {
    const Page = () => {
      const main = useRef<HTMLElement>(null);
      useScrollStop(main);
      return <main ref={main}><p>Long text</p></main>;
    };
    render(<Page />);
    expect(screen.getByRole("main")).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("main")).not.toHaveAttribute("aria-label");
  });

  it("stays out of the way when all of it shows", () => {
    tall = false;
    render(<Box />);
    expect(screen.getByTestId("box")).not.toHaveAttribute("tabindex");
  });
});
