import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useRef, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useFocusAfter } from "./boardFocus";

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { cleanup(); vi.useRealTimers(); });

function Board({ menu }: { menu?: "open" | "closed" }) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [more, setMore] = useState(false);
  return (
    <div ref={box}>
      <button type="button" onClick={() => { focus("card-21"); setMore(true); }}>Show more</button>
      {more && <button type="button" data-focus="card-21">Card 21</button>}
      {menu && <div role="menu" data-state={menu}><button type="button" role="menuitem">Move to bottom</button></div>}
    </div>
  );
}

function showMoreThenGoTo(menu: "open" | "closed") {
  render(<Board menu={menu} />);
  fireEvent.click(screen.getByRole("button", { name: "Show more" }));
  const card = screen.getByRole("button", { name: "Card 21" });
  expect(card).toHaveFocus();
  const item = screen.getByRole("menuitem");
  act(() => { item.focus(); vi.advanceTimersByTime(300); });
  return { card, item };
}

describe("the cursor after a change on a board", () => {
  it("stays in a menu that was opened since", () => {
    const { item } = showMoreThenGoTo("open");
    expect(item).toHaveFocus();
  });

  it("is taken from a menu that is going away", () => {
    const { card } = showMoreThenGoTo("closed");
    expect(card).toHaveFocus();
  });
});
