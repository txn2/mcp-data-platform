import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { unreadCountKey } from "@/api/portal/hooks/notifications";
import { waitingKey } from "@/api/portal/hooks/waiting";
import type { PlexaraDesktop } from "@/lib/desktopApp";
import { useAuthStore } from "@/stores/auth";
import { serve } from "@/test/serve";
import { useLiveItem } from "./items";
import type { ShareOptions } from "./share";
import { useDesktopFrame, useLiveUpdates } from "./useLiveUpdates";

const shared = vi.hoisted(() => ({ o: undefined as ShareOptions | undefined, watched: [] as string[][], stopped: 0, front: false }));

vi.mock("./share", () => ({
  share: (o: ShareOptions) => {
    shared.o = o;
    return {
      watch: (items: string[]) => shared.watched.push(items),
      stop: () => shared.stopped++,
      inFront: () => Promise.resolve(shared.front),
    };
  },
}));

const notify = vi.fn();
let onOpen: (path: string) => void;
const setUnread = vi.fn();
const app: PlexaraDesktop = { version: 1, renewSession: () => Promise.resolve(true), signIn: vi.fn(), setUnread, notify, onOpen: (f) => { onOpen = f; } };

/** What is read again when a chat changed: the list, the number in the bar, and an open one. */
const CHATS = [["chats", "list"], ["chats", "unread"], ["chats", "one"]];

let client: QueryClient;
const wrapper = ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
const tell = (kind: string, id?: string, leads = true) => act(async () => shared.o!.onEvent({ kind, id }, leads));

beforeEach(() => {
  client = new QueryClient();
  shared.o = undefined;
  shared.watched = [];
  shared.stopped = 0;
  shared.front = false;
  window.plexaraDesktop = app;
  useAuthStore.setState({ user: { user_id: "u1", email: "dana@example.com", roles: [], is_admin: false }, authMethod: "cookie", sessionExpired: false });
});

afterEach(() => {
  vi.useRealTimers();
  delete window.plexaraDesktop;
  vi.clearAllMocks();
});

it("reads the counts again when the Inbox changed, and a discussion when something was said there", async () => {
  const stale = vi.spyOn(client, "invalidateQueries");
  const read = vi.fn();
  const other = vi.fn();
  renderHook(() => { useLiveUpdates(); useLiveItem("knowledge_page", "k1", read); useLiveItem("knowledge_page", "k2", other); }, { wrapper });
  expect(shared.o!.name).toBe("portal-live:cookie:u1");
  expect(shared.watched.slice(-1)).toEqual([["knowledge_page:k1", "knowledge_page:k2"]]);

  await tell("discussion", "knowledge_page:k1");
  expect(read).toHaveBeenCalledOnce();
  expect(other).not.toHaveBeenCalled();
  expect(stale).not.toHaveBeenCalled();

  await tell("inbox");
  expect(stale.mock.calls.map(([f]) => f!.queryKey)).toEqual([unreadCountKey, waitingKey]);

  // After a time without a connection everything is read, since anything may have come.
  stale.mockClear();
  await act(async () => shared.o!.onGap());
  expect(stale.mock.calls.map(([f]) => f!.queryKey)).toEqual([unreadCountKey, waitingKey, ...CHATS]);
  expect(read).toHaveBeenCalledTimes(2);
  expect(other).toHaveBeenCalledOnce();
});

it("reads a chat again when it changed, and the list of them at most once a second (#3602)", async () => {
  vi.useFakeTimers();
  const stale = vi.spyOn(client, "invalidateQueries");
  const read = vi.fn();
  renderHook(() => { useLiveUpdates(); useLiveItem("chat", "c1", read); }, { wrapper });
  expect(shared.watched.slice(-1)).toEqual([["chat:c1"]]);
  for (const id of ["c1", "c2", "c1"]) await tell("chat", id);
  expect(read).toHaveBeenCalledTimes(2);
  expect(stale.mock.calls.map(([f]) => f!.queryKey)).toEqual(CHATS);
  await act(async () => vi.advanceTimersByTimeAsync(1_000));
  expect(stale).toHaveBeenCalledTimes(6);
  await act(async () => vi.advanceTimersByTimeAsync(5_000));
  expect(stale).toHaveBeenCalledTimes(6);
  // That somebody writes changes nothing that is kept.
  await tell("chat_writing", "c1");
  expect(stale).toHaveBeenCalledTimes(7);
  expect(read).toHaveBeenCalledTimes(2);
});

it("watches an item while it is on the page, and has no stream without a session", () => {
  const { rerender, unmount } = renderHook(({ id }) => { useLiveUpdates(); useLiveItem("knowledge_page", id, () => undefined); }, { wrapper, initialProps: { id: "k1" } });
  rerender({ id: "k2" });
  expect(shared.watched.slice(-1)).toEqual([["knowledge_page:k2"]]);
  act(() => useAuthStore.setState({ sessionExpired: true }));
  expect(shared.stopped).toBe(1);
  shared.o = undefined;
  unmount();
  expect(shared.o).toBeUndefined();
});

it("shows the alert that the server wrote, once, and none for what is open in front", async () => {
  const asked: string[] = [];
  serve(http.get("/api/v1/portal/desktop/alerts/:id", ({ params }) => {
    asked.push(String(params.id));
    return params.id === "404" ? new HttpResponse(null, { status: 404 }) : HttpResponse.json({ id: String(params.id), title: "Sam Ortiz", body: "", path: "/portal/projects/p1/work/WEB-12" });
  }));
  renderHook(() => useLiveUpdates(), { wrapper });
  expect(shared.o!.app).toBe(true);
  await tell("alert", "11");
  await waitFor(() => expect(notify).toHaveBeenCalledExactlyOnceWith({ id: "11", title: "Sam Ortiz", body: "", path: "/portal/projects/p1/work/WEB-12" }));
  await tell("alert", "11");
  // Another window of the app has the connection, and shows it.
  await tell("alert", "12", false);
  await tell("alert", "12");
  await tell("alert", "404");
  shared.front = true;
  await tell("alert", "13");
  await waitFor(() => expect(asked).toEqual(["11", "404", "13"]));
  expect(notify).toHaveBeenCalledOnce();
});

it("asks again for an alert that could not be read", async () => {
  let answers = 0;
  serve(http.get("/api/v1/portal/desktop/alerts/21", () => (answers++ === 0 ? new HttpResponse(null, { status: 500 }) : HttpResponse.json({ id: "21", title: "Sam Ortiz", body: "", path: "/portal/work" }))));
  renderHook(() => useLiveUpdates(), { wrapper });
  await tell("alert", "21");
  await waitFor(() => expect(answers).toBe(1));
  await waitFor(async () => { await tell("alert", "21"); expect(notify).toHaveBeenCalledOnce(); });
});

it("shows a test alert in one window", async () => {
  renderHook(() => useLiveUpdates(), { wrapper });
  await tell("test", "t1", false);
  expect(notify).not.toHaveBeenCalled();
  await tell("test", "t1");
  expect(notify).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "test-t1", path: "/portal/settings#alerts" }));
});

it("gives the app the number of the Inbox, and opens a clicked alert's page", () => {
  const go = vi.fn();
  const { rerender } = renderHook(({ n }) => useDesktopFrame(n, go), { initialProps: { n: { count: 2 } as { count: number } | undefined } });
  expect(setUnread).toHaveBeenLastCalledWith(2);
  rerender({ n: undefined });
  expect(setUnread).toHaveBeenLastCalledWith(0);
  onOpen("/portal/projects/p1/work/WEB-12#thread-1");
  expect(go).toHaveBeenCalledExactlyOnceWith("/projects/p1/work/WEB-12#thread-1");
  onOpen("https://elsewhere.example.com/portal/x");
  expect(go).toHaveBeenCalledOnce();
});
