import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { useAddress } from "@/components/layout/address";
import { useListAddress } from "./useListAddress";

afterEach(() => window.history.replaceState(null, "", "/"));

it("reads a list from the address and writes it back, keeping what is not its own", () => {
  const navigate = vi.fn();
  const { result } = renderHook(() => useListAddress("/projects?q=sales&f.tag=a&other=1#top", navigate));
  const [state, onState] = result.current;
  expect(state).toMatchObject({ q: "sales", filters: { tag: ["a"] }, page: 1 });
  onState({ ...state, q: "", page: 2 });
  expect(navigate).toHaveBeenCalledWith("/projects?other=1&f.tag=a&page=2#top", { replace: true });
});

/** The list in the portal's own frame, so that the browser's history is the real one. */
function shown(search: string) {
  window.history.replaceState(null, "", `/portal/sites${search}`);
  return renderHook(() => {
    const { currentPath, navigate } = useAddress();
    return useListAddress(currentPath, navigate);
  }).result;
}
const row = (list: ReturnType<typeof shown>) => list.current[2];
const address = () => window.location.pathname + window.location.search;

it("opens a row at an address of its own, and closing it is the step back", async () => {
  const list = shown("?q=sales&page=2");
  const steps = window.history.length;
  expect(row(list).href("7")).toBe("/portal/sites?open=7&q=sales&page=2");
  act(() => row(list).onOpen("7"));
  expect(row(list).id).toBe("7");
  expect(window.history.length).toBe(steps + 1);
  act(() => row(list).onStep("8"));
  expect(address()).toBe("/portal/sites?open=8&q=sales&page=2");
  act(() => row(list).onClose());
  await waitFor(() => expect(row(list).id).toBeNull());
  expect(address()).toBe("/portal/sites?q=sales&page=2");
  expect(window.history.length).toBe(steps + 1);
});

it("closes on the page of the row that was reached last", () => {
  const list = shown("");
  act(() => row(list).onOpen("50"));
  act(() => row(list).onStep("51", { page: 2 }));
  act(() => row(list).onClose());
  expect(row(list).id).toBeNull();
  expect(list.current[0].page).toBe(2);
});

it("closes a row that a link opened without leaving the portal", () => {
  const list = shown("?open=7&f.by=");
  expect(row(list).id).toBe("7");
  act(() => row(list).onClose());
  expect(address()).toBe("/portal/sites?f.by=");
});
