import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { useAddress } from "@/components/layout/address";
import { useListAddress } from "@/lib/useListAddress";
import { SearchInput } from "./SearchInput";

afterEach(() => window.history.replaceState(null, "", "/"));

const box = () => screen.getByRole<HTMLInputElement>("searchbox");
/** Each key goes after what the box shows by then, as a keyboard's does. */
const type = (text: string) => { for (const key of text) fireEvent.change(box(), { target: { value: box().value + key } }); };
const asked = () => new URLSearchParams(window.location.search);

/** A list's box, with its search in the address as every list page has it. */
function List({ onAsk }: { onAsk: (q: string) => void }) {
  const { currentPath, navigate } = useAddress();
  const [state, onState] = useListAddress(currentPath, navigate);
  return <SearchInput type="search" aria-label="Search" value={state.q} onChange={(e) => { onAsk(e.target.value); onState({ ...state, q: e.target.value, page: 1 }); }} />;
}

it("keeps two words typed key by key, and a space at either end", () => {
  render(<List onAsk={vi.fn()} />);
  type("late orders");
  expect(box()).toHaveValue("late orders");
  expect(asked().get("q")).toBe("late orders");
  fireEvent.change(box(), { target: { value: "" } });
  type("  late ");
  expect(box()).toHaveValue("  late ");
  expect(asked().get("q")).toBe("late");
});

it("asks for nothing when only a space is typed, and stays on the page", () => {
  window.history.replaceState(null, "", "/portal/assets?q=late&page=2");
  const onAsk = vi.fn();
  render(<List onAsk={onAsk} />);
  expect(box()).toHaveValue("late");
  type(" ");
  expect(box()).toHaveValue("late ");
  expect(onAsk).not.toHaveBeenCalled();
  expect(asked().get("page")).toBe("2");
  type("o");
  expect(onAsk).toHaveBeenCalledExactlyOnceWith("late o");
});

it("shows the search that is set from outside, whatever was typed", () => {
  function Cleared() {
    const [q, setQ] = useState("");
    return <><SearchInput type="search" aria-label="Search" value={q} onChange={(e) => setQ(e.target.value)} /><button onClick={() => setQ("")}>Clear</button><button onClick={() => setQ("other")}>Other</button></>;
  }
  render(<Cleared />);
  fireEvent.change(box(), { target: { value: "late " } });
  fireEvent.click(screen.getByText("Clear"));
  expect(box()).toHaveValue("");
  fireEvent.click(screen.getByText("Other"));
  expect(box()).toHaveValue("other");
});
