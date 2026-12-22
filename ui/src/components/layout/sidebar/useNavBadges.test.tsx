import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { signIn } from "@/test/applicationHarness";
import { myWorkBadge, useNavBadges } from "./useNavBadges";

// #3261: the My work item carries the count of the reader's work that is late
// or due today, read again every 15 seconds while the page is in view.

let due = 3;
const asked: string[] = [];

beforeEach(() => {
  due = 3;
  asked.length = 0;
  signIn("sam@example.com", false);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const path = new URL(input, window.location.origin).pathname;
      asked.push(path);
      if (path.endsWith("/my-work/count")) return new Response(JSON.stringify({ open: 7, late: 1, due }), { status: 200 });
      return new Response(JSON.stringify({ total: 0, items: [] }), { status: 200 });
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

const counted = () => asked.filter((p) => p.endsWith("/my-work/count")).length;

describe("the My work badge", () => {
  it("says how much is late or due today, and shows nothing at zero", () => {
    expect(myWorkBadge(3)).toEqual({ count: 3, label: "3 late or due today" });
    expect(myWorkBadge(0).count).toBe(0);
  });

  it("counts the late and due work from the count route", async () => {
    const { result } = renderHook(() => useNavBadges(false, true), { wrapper });
    await waitFor(() => expect(result.current["/my-work"]).toEqual({ count: 3, label: "3 late or due today" }));
  });

  it("never asks for the count of a person without My work", async () => {
    const { result } = renderHook(() => useNavBadges(false, false), { wrapper });
    await waitFor(() => expect(asked.length).toBeGreaterThan(0));
    expect(counted()).toBe(0);
    expect(result.current["/my-work"]!.count).toBe(0);
  });

  it("reads the count again every 15 seconds", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { result } = renderHook(() => useNavBadges(false, true), { wrapper });
    await waitFor(() => expect(result.current["/my-work"]!.count).toBe(3));
    due = 0;
    const before = counted();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    await waitFor(() => expect(counted()).toBeGreaterThan(before));
    await waitFor(() => expect(result.current["/my-work"]!.count).toBe(0));
  });
});
