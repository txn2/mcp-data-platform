import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BuildWatch, type BuildStore } from "@/lib/buildWatch";
import { useAuthStore } from "@/stores/auth";
import { BuildNotice, OfflineNotice, UnverifiedNotice } from "./Notices";

function tab(): BuildStore {
  const m = new Map<string, string>();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v) };
}

const NOTICE = "A new version of the portal is available.";

describe("BuildNotice (#2727)", () => {
  it("shows nothing while the page runs the newest build it has heard of", () => {
    render(<BuildNotice watch={new BuildWatch("v1+a", tab())} isBusy={() => true} />);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("shows nothing for a new build while the reader is not busy: the next navigation moves the page", () => {
    const watch = new BuildWatch("v1+a", tab());
    render(<BuildNotice watch={watch} isBusy={() => false} />);
    act(() => watch.observe("v2+b"));
    expect(screen.queryByText(NOTICE)).toBeNull();
  });

  it("with unsaved changes, a new build shows the notice and Load it reloads", () => {
    const watch = new BuildWatch("v1+a", tab());
    const reload = vi.fn();
    render(<BuildNotice watch={watch} isBusy={() => true} reload={reload} />);
    act(() => watch.observe("v2+b"));
    expect(screen.getByRole("status").textContent).toContain(NOTICE);
    fireEvent.click(screen.getByRole("button", { name: "Reload" }));
    expect(reload).toHaveBeenCalledOnce();
  });

  it("shows the notice when a reload for the new build came back on the old one", () => {
    const store = tab();
    const first = new BuildWatch("v1+a", store);
    first.observe("v2+b");
    first.reloadOnNavigate();
    const again = new BuildWatch("v1+a", store);
    render(<BuildNotice watch={again} isBusy={() => false} />);
    act(() => again.observe("v2+b"));
    expect(screen.getByText(NOTICE)).toBeTruthy();
  });

  it("keeps the notice once shown, after the reader stops being busy", () => {
    vi.useFakeTimers();
    try {
      const watch = new BuildWatch("v1+a", tab());
      let busy = true;
      render(<BuildNotice watch={watch} isBusy={() => busy} />);
      act(() => watch.observe("v2+b"));
      expect(screen.getByText(NOTICE)).toBeTruthy();
      busy = false;
      act(() => vi.advanceTimersByTime(3000));
      expect(screen.getByText(NOTICE)).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it("is put away by Not now, and comes back for the version after it", () => {
    const watch = new BuildWatch("v1+a", tab());
    render(<BuildNotice watch={watch} isBusy={() => true} />);
    act(() => watch.observe("v2+b"));
    fireEvent.click(screen.getByRole("button", { name: "Not now" }));
    expect(screen.queryByText(NOTICE)).toBeNull();
    act(() => watch.observe("v3+c"));
    expect(screen.getByText(NOTICE)).toBeTruthy();
  });
});

describe("OfflineNotice (#3290)", () => {
  it("shows while there is no connection, and goes when it is back", () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    render(<QueryClientProvider client={new QueryClient()}><OfflineNotice /></QueryClientProvider>);
    expect(screen.getByRole("status")).toHaveTextContent("No connection. The information shown may be outdated.");
    online.mockReturnValue(true);
    act(() => void window.dispatchEvent(new Event("online")));
    expect(screen.queryByRole("status")).toBeNull();
    online.mockRestore();
  });
});

describe("UnverifiedNotice", () => {
  const me = { user_id: "u-1", roles: [], is_admin: false };
  afterEach(() => useAuthStore.setState({ user: null }));

  it("names the address that was not verified, and not the one made for the account", () => {
    useAuthStore.setState({ user: { ...me, email: "dana-1f2e@unverified.local", unverified_email: "dana@example.com" } });
    render(<UnverifiedNotice />);
    expect(screen.getByRole("status").textContent).toBe("Your sign-in service has not confirmed dana@example.com. Until then, you do not have access to items owned by or shared with this address. Contact an administrator.");
  });

  it("shows nothing for an address that is fine", () => {
    useAuthStore.setState({ user: { ...me, email: "dana@example.com" } });
    render(<UnverifiedNotice />);
    expect(screen.queryByRole("status")).toBeNull();
  });
});
