import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { SignedOut } from "./SignedOut";

const USER = { user_id: "u1", roles: [], is_admin: false };

function Page() {
  const [text, setText] = useState("");
  useUnsavedChangesGuard(text !== "");
  const user = useAuthStore((s) => s.user);
  return user ? <textarea aria-label="Description" value={text} onChange={(e) => setText(e.target.value)} /> : null;
}

const me = (status: number, body: unknown = {}) => vi.fn(async () => new Response(JSON.stringify(body), { status }));
const originalLocation = window.location;
let reload: ReturnType<typeof vi.fn>;

beforeEach(() => {
  reload = vi.fn();
  Object.defineProperty(window, "location", { configurable: true, value: { pathname: "/portal/assets/a1", search: "", hash: "", href: "", reload } });
  window.matchMedia = vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }) as unknown as typeof window.matchMedia;
  useAuthStore.setState({ user: USER, authMethod: "cookie", loading: false, sessionExpired: false });
  render(<QueryClientProvider client={new QueryClient()}><Page /><SignedOut /></QueryClientProvider>);
});
afterEach(() => {
  cleanup();
  Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
  useAuthStore.setState({ user: null, authMethod: null, loading: true, sessionExpired: false });
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const type = (text: string) => fireEvent.change(screen.getByLabelText("Description"), { target: { value: text } });
const signOut = () => act(() => useAuthStore.getState().expireSession());
const question = () => screen.queryByRole("dialog", { name: "Your session has expired" });
const LOGIN = `/portal/auth/login?return_to=${encodeURIComponent("/portal/assets/a1")}`;

describe("signed out while a page is open", () => {
  it("asks nothing before that", () => {
    expect(question()).not.toBeInTheDocument();
  });

  it("goes to the sign-in when nothing would be lost, and cannot be put away", () => {
    signOut();
    expect(question()).toHaveTextContent("You will return to this page.");
    fireEvent.keyDown(question()!, { key: "Escape" });
    expect(question()).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(window.location.href).toBe(LOGIN);
  });

  it("keeps what was typed, signs in beside the page, and goes on for the same person", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    type("half a sentence");
    signOut();
    expect(question()).toHaveTextContent("Your changes are kept while this page stays open.");
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(open).toHaveBeenCalledWith(LOGIN, "_blank", "noopener");
    expect(window.location.href).toBe("");

    vi.stubGlobal("fetch", me(200, USER));
    fireEvent.focus(window);
    await waitFor(() => expect(question()).not.toBeInTheDocument());
    expect(screen.getByLabelText("Description")).toHaveValue("half a sentence");
    expect(reload).not.toHaveBeenCalled();
  });

  it("signs in through the browser in Plexara Desktop, and keeps what was typed", () => {
    const signIn = vi.fn();
    window.plexaraDesktop = { version: 1, renewSession: async () => false, signIn, setUnread: vi.fn(), notify: vi.fn(), onOpen: vi.fn() };
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    type("half a sentence");
    signOut();
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    delete window.plexaraDesktop;
    expect(signIn).toHaveBeenCalledTimes(1);
    expect(open).not.toHaveBeenCalled();
    expect(window.location.href).toBe("");
    expect(screen.getByLabelText("Description")).toHaveValue("half a sentence");
  });

  it("takes the page away and loads it again for another person", async () => {
    type("half a sentence");
    signOut();
    vi.stubGlobal("fetch", me(200, { ...USER, user_id: "u2" }));
    fireEvent.focus(window);
    await waitFor(() => expect(screen.queryByLabelText("Description")).not.toBeInTheDocument());
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
  });

  it("asks who it is once for each return, however often it is refused", async () => {
    const fetched = me(401);
    vi.stubGlobal("fetch", fetched);
    signOut();
    signOut();
    expect(fetched).not.toHaveBeenCalled();
    fireEvent.focus(window);
    fireEvent(document, new Event("visibilitychange"));
    await act(() => new Promise((done) => setTimeout(done, 20)));
    expect(fetched).toHaveBeenCalledTimes(1);
    expect(question()).toBeInTheDocument();
  });
});
