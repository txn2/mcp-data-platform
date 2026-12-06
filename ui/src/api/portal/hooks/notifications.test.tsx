import { describe, it, expect, vi, afterEach } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { useMarkReadAbout } from "./notifications";

// Opening what a notification is about marks it read (#2906): the page hands
// the hook the item's or thread's id once it has loaded.

function harness(id: string | undefined, marked = 1) {
  const fetchMock = vi.fn(() => Promise.resolve(new Response(JSON.stringify({ marked }), { status: 200 })));
  vi.stubGlobal("fetch", fetchMock);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidated: unknown[][] = [];
  vi.spyOn(qc, "invalidateQueries").mockImplementation((filters?: { queryKey?: unknown }) => {
    invalidated.push((filters?.queryKey as unknown[]) ?? []);
    return Promise.resolve();
  });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  const view = renderHook(({ itemId }: { itemId: string | undefined }) => useMarkReadAbout(itemId), {
    wrapper,
    initialProps: { itemId: id },
  });
  return { fetchMock, invalidated, view };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("useMarkReadAbout", () => {
  it("marks the reader's notifications about the item read and refreshes the Inbox", async () => {
    const { fetchMock, invalidated } = harness("thr_1");
    await waitFor(() => expect(invalidated).toContainEqual(["my-notifications"]));
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/portal/notifications/read");
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({ item_id: "thr_1" });
  });

  it("sends nothing until the item has loaded", () => {
    const { fetchMock } = harness(undefined);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("refreshes nothing when no row was unread", async () => {
    const { fetchMock, invalidated } = harness("a1", 0);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    await Promise.resolve();
    expect(invalidated).toEqual([]);
  });

  it("marks again when the page moves to another item", async () => {
    const { fetchMock, view } = harness("a1");
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    view.rerender({ itemId: "a2" });
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
  });
});
