import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

// Hold the branding payload the mocked hook returns, so each test can vary it.
const { branding } = vi.hoisted(() => ({ branding: { value: null as unknown } }));
vi.mock("@/api/portal/hooks", () => ({
  useBranding: () => ({ data: branding.value, isLoading: false, refetch: async () => {} }),
}));

import { AccessDenied } from "./AccessDenied";
import { useAuthStore } from "@/stores/auth";

// jsdom has no matchMedia; the component reads it for theme detection.
beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }) as unknown as typeof window.matchMedia;
  branding.value = null;
});

afterEach(() => {
  useAuthStore.setState({ accessDenied: false, deniedEmail: "", authMethod: null });
  vi.restoreAllMocks();
});

describe("AccessDenied", () => {
  it("says that signing in worked and access is what is missing", () => {
    render(<AccessDenied />);
    expect(screen.getByRole("heading", { name: "You do not have access yet" })).toBeInTheDocument();
    expect(screen.getByText(/this account does not have access to/)).toBeInTheDocument();
  });

  // Naming the refused account is the whole point: it is what the person has to
  // tell an administrator to get granted.
  it("names the account that was refused", () => {
    useAuthStore.setState({ deniedEmail: "nobody@example.com" });
    render(<AccessDenied />);
    expect(screen.getByText(/nobody@example.com/)).toBeInTheDocument();
    expect(screen.getByText(/Signed in as/i)).toBeInTheDocument();
  });

  it("omits the account row when the server named no address", () => {
    useAuthStore.setState({ deniedEmail: "" });
    render(<AccessDenied />);
    expect(screen.queryByText(/Signed in as/i)).not.toBeInTheDocument();
  });

  // Offering sign-in would loop the caller through an identity provider that
  // already accepted them; the way out is a different account.
  it("offers another account rather than sign in", () => {
    render(<AccessDenied />);
    expect(screen.getByRole("button", { name: "Use another account" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^sign in/i })).not.toBeInTheDocument();
  });

  it("signs out through the store when the button is clicked", () => {
    const logout = vi.fn();
    useAuthStore.setState({ logout });
    render(<AccessDenied />);

    fireEvent.click(screen.getByRole("button", { name: "Use another account" }));

    expect(logout).toHaveBeenCalledTimes(1);
  });

  it("renders the deployment's portal title when branding configures one", () => {
    branding.value = { portal_title: "ACME Data" };
    render(<AccessDenied />);
    expect(screen.getByText("ACME Data")).toBeInTheDocument();
  });

  it("falls back to the default title with no branding", () => {
    render(<AccessDenied />);
    expect(screen.getByText("MCP Data Platform")).toBeInTheDocument();
  });

  describe("looking again", () => {
    const answer = (status: number, body: unknown) => vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify(body), { status }));
    const look = () => fireEvent.click(screen.getByRole("button", { name: "Check again" }));

    beforeEach(() => useAuthStore.setState({ accessDenied: true, authMethod: "cookie", user: null }));
    afterEach(() => useAuthStore.setState({ user: null }));

    it("says so when nothing changed", async () => {
      answer(403, { email: "nobody@example.com" });
      render(<AccessDenied />);
      look();
      expect(await screen.findByRole("status")).toHaveTextContent("You still do not have access. Checked just now.");
    });

    it("goes in only when the person goes on", async () => {
      answer(200, { user_id: "u1", roles: [], is_admin: false });
      render(<AccessDenied />);
      look();
      const on = await screen.findByRole("button", { name: "Continue" });
      await waitFor(() => expect(screen.getByRole("heading", { name: "You now have access" })).toHaveFocus());
      expect(useAuthStore.getState().user).toBeNull();
      fireEvent.click(on);
      expect(useAuthStore.getState().user?.user_id).toBe("u1");
    });

    it("does not call it a refusal when nobody answered", async () => {
      vi.spyOn(globalThis, "fetch").mockRejectedValue(new TypeError("Failed to fetch"));
      render(<AccessDenied />);
      look();
      expect(await screen.findByRole("status")).toHaveTextContent("Your access could not be checked. Try again.");
      expect(useAuthStore.getState().accessDenied).toBe(true);
    });
  });
});
