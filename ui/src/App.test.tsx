import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";

// An approval link opened signed out (#3174): the sign-in screen stands at the
// request's own address, and signing in shows that request.

// The portal is built to be served at /portal/, which the app reads as it loads.
vi.stubEnv("BASE_URL", "/portal/");
const { App } = await import("./App");

const REQUEST = "/portal/approvals/apr_handler_paying";

beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }) as unknown as typeof window.matchMedia;
  sessionStorage.clear();
  window.history.replaceState({}, "", REQUEST);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const signedIn = new Headers(init?.headers).get("X-API-Key") === "key-1";
      if (url.pathname === "/api/v1/portal/me" && !signedIn) return new Response("{}", { status: 401 });
      return (await getResponse(handlers, new Request(url, init))) ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  sessionStorage.clear();
  window.history.replaceState({}, "", "/");
});

describe("an approval link opened signed out (#3174)", () => {
  it("asks for a sign-in, then shows the request it named", async () => {
    render(<App />);
    expect(await screen.findByText("Sign in to open this approval request.")).toBeInTheDocument();
    expect(screen.queryByTestId("approval-apr_handler_paying")).toBeNull();
    fireEvent.change(screen.getByPlaceholderText("X-API-Key"), { target: { value: "key-1" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with API key" }));
    expect(await screen.findByTestId("approval-apr_handler_paying", undefined, { timeout: 10_000 })).toBeInTheDocument();
    expect(window.location.pathname).toBe(REQUEST);
  }, 20_000);
});
