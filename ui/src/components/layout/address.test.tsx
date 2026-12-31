import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { inBase } from "@/lib/inApp";
import { useAddress } from "./address";

afterEach(() => {
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

/** The portal at an address, and what it loaded in full. */
function shell(at: string) {
  window.history.replaceState(null, "", at);
  const assign = vi.fn();
  const { pathname, search, hash, origin, href } = window.location;
  vi.stubGlobal("location", { pathname, search, hash, origin, href, assign });
  return { assign, ...renderHook(() => useAddress()) };
}

it("loads a page the server draws in full, as a shared one", () => {
  const { assign, result } = shell(inBase("/feedback"));
  act(() => result.current.navigate("/view/2f1c?x=1"));
  expect(assign).toHaveBeenCalledWith(inBase("/view/2f1c?x=1"));
  expect(result.current.currentPath).toBe("/feedback");
});

it("opens a page of its own without loading it", () => {
  const { assign, result } = shell(inBase("/feedback"));
  act(() => result.current.navigate("/assets/a-1"));
  expect(assign).not.toHaveBeenCalled();
  expect(result.current.currentPath).toBe("/assets/a-1");
});
