import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { PickSource } from "./picker";
import { useOffers } from "./pickerOffers";

const PRIYA = { id: "priya@example.com", name: "Priya Patel" };
const SAM = { id: "sam@example.com", name: "Sam Ortiz" };
const source = (more: Partial<PickSource>): PickSource => ({ word: ["person", "people"], placeholder: "Search", onSearch: () => {}, ...more });

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

it("keeps the lines that still fit while the page asks for the next answer", () => {
  const { result, rerender } = renderHook(({ of, text }) => useOffers(of, text, true), { initialProps: { of: source({ items: [PRIYA, SAM] }), text: "" } });
  const say = () => result.current.items.map((i) => i.name);
  rerender({ of: source({ items: [PRIYA, SAM] }), text: "pri" });
  expect(say()).toEqual(["Priya Patel"]);
  act(() => vi.advanceTimersByTime(300));
  // A hook asked for another text has nothing until it is answered.
  rerender({ of: source({ items: [], loading: true }), text: "pri" });
  expect(say()).toEqual(["Priya Patel"]);
  expect(result.current.loading).toBe(true);
  rerender({ of: source({ items: [], total: 0 }), text: "pri" });
  expect(say()).toEqual([]);
  expect(result.current.loading).toBe(false);
});

it("shows what is found so far, and says that more is on its way", async () => {
  let finish = (_: { items: typeof PRIYA[] }) => {};
  const search: PickSource["search"] = (_, __, partly) => {
    partly?.({ items: [PRIYA] });
    return new Promise((done) => { finish = done; });
  };
  const { result } = renderHook(() => useOffers({ word: ["person", "people"], placeholder: "Search", search }, "", true));
  await act(() => vi.advanceTimersByTimeAsync(1));
  expect(result.current).toMatchObject({ items: [PRIYA], loading: true, failed: false });
  await act(async () => finish({ items: [PRIYA, SAM] }));
  expect(result.current).toMatchObject({ items: [PRIYA, SAM], loading: false });
});

it("keeps what was found so far when the rest cannot be read", async () => {
  const search: PickSource["search"] = async (_, __, partly) => {
    partly?.({ items: [PRIYA] });
    throw new Error("down");
  };
  const { result } = renderHook(() => useOffers({ word: ["person", "people"], placeholder: "Search", search }, "", true));
  await act(() => vi.advanceTimersByTimeAsync(1));
  expect(result.current).toMatchObject({ items: [PRIYA], loading: false, failed: true });
});
