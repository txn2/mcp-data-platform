import { describe, it, expect, vi, afterEach } from "vitest";
import { renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { usePublishLatest } from "./publishedVersion";

// Each published-version change goes to its route and returns the asset as it
// now reads, which replaces the cached copy; the status history is marked
// stale, since publishing is recorded there and may set the status (#2510).

function harness<T>(hook: () => T, body: unknown = { id: "a1", published_version: 3 }, status = 200) {
  const fetchMock = vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status })));
  vi.stubGlobal("fetch", fetchMock);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(["asset", "a1"], { id: "a1", is_owner: false, share_permission: "editor" });
  const invalidated: unknown[][] = [];
  vi.spyOn(qc, "invalidateQueries").mockImplementation((filters?: { queryKey?: unknown }) => {
    invalidated.push((filters?.queryKey as unknown[]) ?? []);
    return Promise.resolve();
  });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  const { result } = renderHook(hook, { wrapper });
  const call = () => {
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit | undefined];
    return { url, method: init?.method ?? "GET", body: init?.body ? JSON.parse(String(init.body)) : undefined };
  };
  return { result, invalidated, call, qc };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("published-version mutations", () => {
  it("publishes the latest, naming the version that was looked at", async () => {
    const { result, call } = harness(() => usePublishLatest());
    await result.current.mutateAsync({ id: "a1", version: 3 });
    expect(call()).toEqual({ url: "/api/v1/portal/assets/a1/published-version/latest", method: "POST", body: { version: 3 } });
  });
});
