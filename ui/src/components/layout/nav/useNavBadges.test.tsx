import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { signIn } from "@/test/applicationHarness";
import { useNavBadges } from "./useNavBadges";

// #3600, #3709: the Inbox carries what waits on the reader by name, and Work
// their work that is overdue or due today, and Chat (#3602) what others wrote
// since they read it, read again every 15 seconds while the
// page is in view. Nothing else in the bar has a number.

let due = 3;
let waits = 0;
let unread = 0;
const asked: string[] = [];

beforeEach(() => {
  due = 3;
  waits = 0;
  unread = 0;
  asked.length = 0;
  signIn("sam@example.com", false);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const path = new URL(input, window.location.origin).pathname;
      asked.push(path);
      if (path.endsWith("/my-work/count")) return new Response(JSON.stringify({ open: 7, late: 1, due }), { status: 200 });
      if (path.endsWith("/chats/unread")) return new Response(JSON.stringify({ unread }), { status: 200 });
      return new Response(JSON.stringify({ total: waits, data: [], items: [], queues: [{ name: "administrators", total: 9, data: [] }], waiting: { count: 10 } }), { status: 200 });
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

describe("the numbers of the bar", () => {
  it.each([
    [3, 2, 5, "3 items need your attention", "2 work items overdue or due today", "5 unread messages"],
    [1, 1, 1, "1 item needs your attention", "1 work item overdue or due today", "1 unread message"],
    [0, 0, 0, "", "", ""],
  ])("counts %i requests in the Inbox, %i work items in Work and %i messages in Chat, and nothing else", async (waiting, late, wrote, inbox, work, chat) => {
    waits = waiting;
    due = late;
    unread = wrote;
    signIn("root@example.com", true);
    const { result } = renderHook(() => useNavBadges(true), { wrapper });
    await waitFor(() => expect(result.current).toEqual({ "/feedback": { count: waiting, label: inbox }, "/chat": { count: wrote, label: chat }, "/work": { count: late, label: work } }));
    expect(asked.some((p) => p.includes("insights"))).toBe(false);
  });

  it("never asks for the counts of a person without the pages Work and Chat", async () => {
    const { result } = renderHook(() => useNavBadges(false), { wrapper });
    await waitFor(() => expect(asked.length).toBeGreaterThan(0));
    expect(counted()).toBe(0);
    expect(asked.filter((p) => p.endsWith("/chats/unread"))).toEqual([]);
    expect(result.current["/work"]!.count).toBe(0);
    expect(result.current["/chat"]!.count).toBe(0);
  });

  it("reads the count again every 15 seconds", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { result } = renderHook(() => useNavBadges(true), { wrapper });
    await waitFor(() => expect(result.current["/work"]!.count).toBe(3));
    due = 0;
    const before = counted();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    await waitFor(() => expect(counted()).toBeGreaterThan(before));
    await waitFor(() => expect(result.current["/work"]!.count).toBe(0));
  });
});
