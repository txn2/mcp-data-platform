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
