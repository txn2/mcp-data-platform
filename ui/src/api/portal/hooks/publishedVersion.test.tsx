import { describe, it, expect, vi, afterEach } from "vitest";
import { renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { newerThanPublished, usePublishLatest, usePublishVersion, useStopPinning } from "./publishedVersion";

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
  it("publishes a version and keeps the caller's own fields on the cached asset", async () => {
    const { result, call, invalidated, qc } = harness(() => usePublishVersion());
    await result.current.mutateAsync({ id: "a1", version: 3 });
    expect(call()).toEqual({ url: "/api/v1/portal/assets/a1/published-version", method: "PUT", body: { version: 3 } });
    expect(qc.getQueryData(["asset", "a1"])).toMatchObject({ published_version: 3, is_owner: false, share_permission: "editor" });
    expect(invalidated).toContainEqual(["asset-mark-history", "a1"]);
    expect(invalidated).toContainEqual(["assets"]);
  });

  it("publishes the latest", async () => {
    const { result, call } = harness(() => usePublishLatest());
    await result.current.mutateAsync("a1");
    expect(call()).toEqual({ url: "/api/v1/portal/assets/a1/published-version/latest", method: "POST", body: undefined });
  });

  it("stops pinning", async () => {
    const { result, call } = harness(() => useStopPinning(), { id: "a1" });
    await result.current.mutateAsync("a1");
    expect(call()).toEqual({ url: "/api/v1/portal/assets/a1/published-version", method: "DELETE", body: undefined });
  });

  it("surfaces the server's refusal", async () => {
    const { result } = harness(() => usePublishLatest(), { detail: "this asset is in a released application" }, 409);
    await expect(result.current.mutateAsync("a1")).rejects.toThrow("this asset is in a released application");
  });
});

describe("newerThanPublished", () => {
  it("is true only for a pin behind the newest on an asset no release sets", () => {
    expect(newerThanPublished({ current_version: 5 })).toBe(false);
    expect(newerThanPublished({ current_version: 5, published_version: 5 })).toBe(false);
    expect(newerThanPublished({ current_version: 5, published_version: 3 })).toBe(true);
    expect(newerThanPublished({ current_version: 5, published_version: 3, released_version: 2 })).toBe(false);
  });
});
