import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import type { DesktopSignIn } from "@/api/portal/hooks/desktop";
import { DesktopPages, isDesktopPage } from "./DesktopPages";
import { deviceOf, setupLink } from "./downloads";

const server = setupServer();
beforeAll(() => server.listen());
afterAll(() => server.close());

const location = window.location;
const assign = vi.fn();

function at(pathname: string) {
  Object.defineProperty(window, "location", { configurable: true, value: { pathname, search: "", hash: "", href: `https://inside.example.com${pathname}`, origin: "https://inside.example.com", host: "inside.example.com", assign } });
}

function show(pathname: string, ...answers: Parameters<typeof server.use>) {
  at(pathname);
  server.use(...answers);
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><DesktopPages /></QueryClientProvider>);
}

beforeEach(() => {
  assign.mockClear();
  window.matchMedia = vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  server.resetHandlers();
  Object.defineProperty(window, "location", { configurable: true, value: location });
});

const branding = (desktop?: object) => http.get("*/api/v1/admin/public/branding", () => HttpResponse.json({ name: "acme", portal_title: "ACME Portal", desktop }));

describe("the setup link", () => {
  it.each(["ACME", "R&D = 100% #1", "Büro Zürich", "データ基盤", "a+b?c&url=https://evil.example.com"])("carries the name %s as it is", (name) => {
    const link = new URL(setupLink("https://data.example.com", name));
    expect([link.protocol, link.host]).toEqual(["plexara:", "connect"]);
    expect(Object.fromEntries(link.searchParams)).toEqual({ v: "1", url: "https://data.example.com", name });
  });

  it("leads to the address people sign in at, wherever the page was opened", async () => {
    show("/portal/desktop", branding({ version: 1, enabled: true, name: "ACME & Co", url: "https://data.example.com/" }));
    const link = new URL((await screen.findByRole("link", { name: "Set up the app" })).getAttribute("href")!);
    expect(link.searchParams.get("url")).toBe("https://data.example.com");
    expect(link.searchParams.get("name")).toBe("ACME & Co");
    expect(screen.getByText("data.example.com")).toBeInTheDocument();
  });

  it("leads here when the platform names no address", async () => {
    show("/portal/desktop", branding({ version: 1, enabled: true, name: "ACME" }));
    const link = new URL((await screen.findByRole("link", { name: "Set up the app" })).getAttribute("href")!);
    expect(link.searchParams.get("url")).toBe("https://inside.example.com");
  });

  it.each([[{ version: 1, enabled: false, name: "ACME" }], [undefined]])("is not there when the app is turned off, or not known: %o", async (desktop) => {
    show("/portal/desktop", branding(desktop));
    expect(await screen.findByText(/is turned off for ACME Portal/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Set up the app" })).toBeNull();
  });
});

describe("the question about a sign-in", () => {
  const ask: DesktopSignIn = { state: "ask", token: "t-1", name: "Ana Silva", email: "ana@example.com", device: "anas-laptop", other: "/portal/auth/desktop?state=s&account=other" };
  const question = (is: DesktopSignIn = ask) => http.get("*/portal/auth/desktop/request", () => HttpResponse.json(is));
  const sent: unknown[] = [];
  const answers = (to: string, status: number, body?: object) =>
    http.post(`*/portal/auth/desktop/${to}`, async ({ request }) => {
      sent.push(await request.json());
      return body ? HttpResponse.json(body, { status }) : new HttpResponse(null, { status });
    });
  beforeEach(() => { sent.length = 0; });

  it("opens the app after a yes, with what the platform answered", async () => {
    show("/portal/desktop/sign-in", branding(), question(), answers("confirm", 200, { open: "plexara://auth?v=1&code=c", seconds: 60 }));
    expect(await screen.findByText("anas-laptop")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Use another account" })).toHaveAttribute("href", ask.other);
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith("plexara://auth?v=1&code=c"));
    expect(sent).toEqual([{ token: "t-1" }]);
    expect(screen.getByRole("link", { name: "Open Plexara Desktop" })).toHaveAttribute("href", "plexara://auth?v=1&code=c");
  });

  it("opens nothing after a no", async () => {
    show("/portal/desktop/sign-in", branding(), question(), answers("cancel", 204));
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(await screen.findByText("The sign-in was canceled")).toBeInTheDocument();
    expect(assign).not.toHaveBeenCalled();
  });

  it("says when it is too late, and keeps the question when the platform failed", async () => {
    show("/portal/desktop/sign-in", branding(), question(), answers("confirm", 503));
    fireEvent.click(await screen.findByRole("button", { name: "Continue" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("You are not signed in yet.");
    server.use(answers("confirm", 410, { detail: "This sign-in is no longer valid." }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    expect(await screen.findByText("This sign-in is no longer valid")).toBeInTheDocument();
    expect(assign).not.toHaveBeenCalled();
  });

  it("leads back to the app when there is nothing to try again", async () => {
    show("/portal/desktop/sign-in", branding(), question({ state: "failed", error: "invalid_request" }));
    expect(await screen.findByText("Go to Plexara Desktop and select Sign in again.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Try again" })).toBeNull();
  });
});

describe("where these pages are", () => {
  it.each([["/portal/desktop", true], ["/portal/desktop/", true], ["/portal/desktop/sign-in", true], ["/portal/", false], ["/portal/desktops", false]])("%s: %s", (path, is) => {
    at(path);
    expect(isDesktopPage()).toBe(is);
  });

  it.each([
    ["Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", 0, "mac"],
    ["Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", 5, "phone"],
    ["Mozilla/5.0 (Windows NT 10.0; Win64; x64)", 10, "windows"],
    ["Mozilla/5.0 (X11; Linux x86_64)", 0, "linux"],
    ["Mozilla/5.0 (Linux; Android 16; Pixel 9)", 5, "phone"],
    ["Mozilla/5.0 (iPhone; CPU iPhone OS 20_0 like Mac OS X)", 5, "phone"],
  ] as const)("a reader with %s and %i touches is on: %s", (userAgent, maxTouchPoints, is) => {
    expect(deviceOf({ userAgent, maxTouchPoints })).toBe(is);
  });
});
