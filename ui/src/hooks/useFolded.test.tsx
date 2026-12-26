import { useRef } from "react";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useFolded } from "./useFolded";

const NEEDS = 900;
let room = 0;

// A browser without layout: the last thing stands on a second line where all of them need more room.
beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(36);
  vi.spyOn(HTMLElement.prototype, "offsetTop", "get").mockImplementation(function (this: HTMLElement) {
    return this.textContent === "Order" && this.parentElement!.children.length > 2 && room < NEEDS ? 44 : 0;
  });
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function Bar({ width, on = true, open = false }: { width: number; on?: boolean; open?: boolean }) {
  room = width;
  const bar = useRef<HTMLDivElement>(null);
  const folded = useFolded(bar, on, width, "kind,owner");
  return (
    <div ref={bar}>
      <span>Search</span>
      {!folded && <span aria-expanded={open}>Owner</span>}
      <span>Order</span>
    </div>
  );
}
const owner = () => screen.queryByText("Owner");

it("draws less where the bar needs a second line, and all of it once there is room", () => {
  const { rerender } = render(<Bar width={800} />);
  expect(owner()).toBeNull();
  rerender(<Bar width={700} />);
  expect(owner()).toBeNull();
  rerender(<Bar width={1000} />);
  expect(owner()).not.toBeNull();
});

it("leaves a bar alone that has room, is not asked to fold, or has something open", () => {
  const { rerender } = render(<Bar width={1000} />);
  expect(owner()).not.toBeNull();
  rerender(<Bar width={800} open />);
  expect(owner()).not.toBeNull();
  rerender(<Bar width={800} on={false} />);
  expect(owner()).not.toBeNull();
});
