import { describe, it, expect, vi, afterEach } from "vitest";
import { createElement } from "react";
import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  usePlatformFeedbackList,
  usePlatformFeedbackPrompts,
  useResendPlatformFeedback,
  useSetPlatformFeedbackSettings,
  useSetPlatformFeedbackStatus,
} from "./platformFeedback";

function wrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return ({ children }: { children: React.ReactNode }) => createElement(QueryClientProvider, { client: qc }, children);
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));

describe("platform feedback hooks (#2820)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("lists posts with the filter as query parameters", async () => {
    const fetchMock = vi.fn((_url: string) => json({ posts: [], total: 0, stats: { open: 0, reports_this_week: 0, refused_this_week: 0, delivery_failures: 0 } }));
    vi.stubGlobal("fetch", fetchMock);
    const { result } = renderHook(() => usePlatformFeedbackList({ status: "open", tool: "manage_asset", q: "shared" }), { wrapper: wrapper() });
    await vi.waitFor(() => expect(result.current.isSuccess).toBe(true));
    const url = fetchMock.mock.calls[0]![0];
    expect(url).toContain("/api/v1/admin/platform-feedback?");
    expect(url).toContain("status=open");
    expect(url).toContain("tool=manage_asset");
    expect(url).toContain("q=shared");
  });

  it("saves the settings with PUT", async () => {
    const fetchMock = vi.fn((_url: string, _init?: RequestInit) => json({ enabled: true, recipients: { people: [], personas: [], channels: ["ops"] }, personas: [], session_limit: 5, persona_daily_limit: 50 }));
    vi.stubGlobal("fetch", fetchMock);
    const { result } = renderHook(() => useSetPlatformFeedbackSettings(), { wrapper: wrapper() });
    await act(() => result.current.mutateAsync({
      enabled: true,
      recipients: { people: [], personas: [], channels: ["ops"] },
      personas: [],
      session_limit: 5,
      persona_daily_limit: 50,
    }));
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toContain("/api/v1/admin/settings/platform-feedback");
    expect(init?.method).toBe("PUT");
    expect(JSON.parse(String(init?.body))).toMatchObject({ enabled: true, recipients: { channels: ["ops"] } });
  });

  it("sets a status, answered with the post as stored (#3109), and resends to a channel", async () => {
    const stored = { id: "pfb_1", status: "done", status_release: "v1.172.0", status_changed_by: "admin@example.com", reports: [], deliveries: [] };
    const fetchMock = vi.fn((url: string, _init?: RequestInit) =>
      Promise.resolve(url.endsWith("/status") ? new Response(JSON.stringify(stored), { status: 200 }) : new Response(null, { status: 204 })));
    vi.stubGlobal("fetch", fetchMock);
    const status = renderHook(() => useSetPlatformFeedbackStatus("pfb_1"), { wrapper: wrapper() });
    const answer = await act(() => status.result.current.mutateAsync({ status: "done", release: "v1.172.0" }));
    expect(answer).toMatchObject({ status: "done", status_release: "v1.172.0" });
    expect(fetchMock.mock.calls[0]![0]).toContain("/platform-feedback/pfb_1/status");
    expect(JSON.parse(String(fetchMock.mock.calls[0]![1]?.body))).toEqual({ status: "done", release: "v1.172.0" });
    const resend = renderHook(() => useResendPlatformFeedback("pfb_1"), { wrapper: wrapper() });
    await act(() => resend.result.current.mutateAsync("ops"));
    expect(fetchMock.mock.calls[1]![0]).toContain("/platform-feedback/pfb_1/resend");
    expect(JSON.parse(String(fetchMock.mock.calls[1]![1]?.body))).toEqual({ channel: "ops" });
  });

  it("throws the server's refusal", async () => {
    vi.stubGlobal("fetch", vi.fn(() => json({ detail: "status is open, planned, done or declined" }, 400)));
    const { result } = renderHook(() => useSetPlatformFeedbackStatus("pfb_1"), { wrapper: wrapper() });
    await expect(act(() => result.current.mutateAsync({ status: "open" }))).rejects.toThrow("status is open, planned, done or declined");
  });

  it("asks for improvements ranked by demand (#2885)", async () => {
    const fetchMock = vi.fn((_url: string) => json({ posts: [], total: 0, stats: {} }));
    vi.stubGlobal("fetch", fetchMock);
    const { result } = renderHook(() => usePlatformFeedbackList({ kind: "improvement", rank: true }), { wrapper: wrapper() });
    await vi.waitFor(() => expect(result.current.isSuccess).toBe(true));
    const url = fetchMock.mock.calls[0]![0];
    expect(url).toContain("kind=improvement");
    expect(url).toContain("rank=true");
  });

  it("reads the prompts per persona for a period (#2885)", async () => {
    const fetchMock = vi.fn((_url: string) => json({ days: 30, personas: [] }));
    vi.stubGlobal("fetch", fetchMock);
    const { result } = renderHook(() => usePlatformFeedbackPrompts(30), { wrapper: wrapper() });
    await vi.waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(fetchMock.mock.calls[0]![0]).toContain("/api/v1/admin/platform-feedback/prompts?days=30");
    expect(result.current.data?.days).toBe(30);
  });
});

describe("useSetPlatformFeedbackStatus cache (#3109)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("updates the loaded list row and the open post from the answer, and marks the lists to be read again", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const listKey = ["platform-feedback", "list", {}];
    qc.setQueryData(listKey, {
      posts: [{ id: "pfb_1", status: "open" }, { id: "pfb_2", status: "open" }],
      total: 2, stats: {}, facets: {},
    });
    const stored = { id: "pfb_1", status: "declined", status_reason: "covered", reports: [], deliveries: [] };
    const fetchMock = vi.fn(() => Promise.resolve(new Response(JSON.stringify(stored), { status: 200 })));
    vi.stubGlobal("fetch", fetchMock);
    const wrap = ({ children }: { children: React.ReactNode }) => createElement(QueryClientProvider, { client: qc }, children);
    const { result } = renderHook(() => useSetPlatformFeedbackStatus("pfb_1"), { wrapper: wrap });
    await act(() => result.current.mutateAsync({ status: "declined", reason: "covered" }));
    const page = qc.getQueryData<{ posts: { id: string; status: string; status_reason?: string; reports?: unknown }[] }>(listKey)!;
    expect(page.posts[0]).toMatchObject({ status: "declined", status_reason: "covered" });
    expect(page.posts[0]).not.toHaveProperty("reports");
    expect(page.posts[1]).toMatchObject({ status: "open" });
    expect(qc.getQueryData(["platform-feedback", "post", "pfb_1"])).toMatchObject({ status: "declined" });
    // The post is not read again; a list's membership and counts are.
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(qc.getQueryState(listKey)?.isInvalidated).toBe(true);
    expect(qc.getQueryState(["platform-feedback", "post", "pfb_1"])?.isInvalidated).toBe(false);
  });
});
