import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ClientRegistration, ConnectionOAuthStatus } from "@/api/admin/types";

const register = vi.hoisted(() => ({
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  error: null as Error | null,
}));
vi.mock("@/api/admin/hooks", () => ({
  useConnectionOAuthStatus: vi.fn(),
  useConnectionAuthEvents: () => ({ data: [], isLoading: false }),
  useReacquireConnectionOAuth: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useStartConnectionOAuth: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useRegisterConnectionClient: () => register,
}));

import { useConnectionOAuthStatus } from "@/api/admin/hooks";
import { ConnectionOAuthStatusCard } from "../ConnectionOAuthStatusCard";

const REGISTERED: ClientRegistration = {
  method: "registered",
  issuer: "https://login.vendor.example.com",
  client_id: "c_7f31ab02",
  registered_at: "2026-12-22T16:12:00Z",
  registered_by: "alex@example.com",
  needs_registration: false,
};

function show(registration: ClientRegistration | undefined, status: Partial<ConnectionOAuthStatus> = {}) {
  vi.mocked(useConnectionOAuthStatus).mockReturnValue({
    data: { configured: true, token_acquired: false, has_refresh_token: false, needs_reauth: true, registration, ...status },
    isLoading: false,
    error: null,
  } as unknown as ReturnType<typeof useConnectionOAuthStatus>);
  render(<ConnectionOAuthStatusCard kind="mcp" name="vendor-tasks" authMode="oauth" grant="authorization_code" />);
}
const signedIn = {
  token_acquired: true,
  needs_reauth: false,
  has_refresh_token: true,
  authenticated_by: "alex@example.com",
  authenticated_at: new Date(Date.now() - 3 * 60_000).toISOString(),
  expires_at: new Date(Date.now() + 57 * 60_000).toISOString(),
};
const button = (name: string) => screen.queryByRole("button", { name });

beforeEach(() => {
  register.mutate.mockReset();
  register.error = null;
});

describe("the status of a client the platform registered (#3249)", () => {
  it("says it was registered automatically, when, by whom and where", () => {
    show(REGISTERED);
    expect(screen.getByText("Registered automatically")).toBeInTheDocument();
    expect(screen.getByText(/2026.*, by alex@example\.com$/)).toBeInTheDocument();
    expect(screen.getByText("https://login.vendor.example.com")).toBeInTheDocument();
    expect(screen.getByText("c_7f31ab02")).toBeInTheDocument();
    expect(screen.getByText("Needs sign-in")).toBeInTheDocument();
    expect(screen.getByText("Not yet")).toBeInTheDocument();
    expect(button("Connect")).toBeInTheDocument();
    expect(button("Register again")).toBeInTheDocument();
  });

  it("says who signed in and what it holds", () => {
    show(REGISTERED, signedIn);
    expect(screen.getByText("Connected")).toBeInTheDocument();
    expect(screen.getByText("alex@example.com, 3 minutes ago")).toBeInTheDocument();
    expect(screen.getByText("Expires in 57 minutes")).toBeInTheDocument();
    expect(screen.getByText("Held")).toBeInTheDocument();
    expect(button("Reconnect")).toBeInTheDocument();
  });

  it("has nothing to repeat for the metadata document", () => {
    show({ ...REGISTERED, method: "metadata_document" }, signedIn);
    expect(screen.getByText("Identified by the platform's metadata document")).toBeInTheDocument();
    expect(screen.getByText("Since")).toBeInTheDocument();
    expect(button("Register again")).toBeNull();
  });

  it.each([
    ["a client the service forgot", {}, "The sign-in service no longer knows this client"],
    ["an expired secret", { secret_expires_at: "2020-01-01T00:00:00Z" }, "This client's secret has expired"],
  ])("offers only a new registration for %s", (_what, extra, title) => {
    show({ ...REGISTERED, ...extra, needs_registration: true }, signedIn);
    expect(screen.getByText(title)).toBeInTheDocument();
    expect(screen.getByText(/Calls through vendor-tasks fail until/)).toBeInTheDocument();
    expect(screen.getByText("Needs a new registration")).toBeInTheDocument();
    for (const name of ["Connect", "Reconnect", "Refresh now"]) expect(button(name)).toBeNull();
    expect(screen.queryByText("Signed in")).toBeNull();
  });

  it("asks before registering again, and says what stops", () => {
    show(REGISTERED, signedIn);
    fireEvent.click(button("Register again")!);
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("Register vendor-tasks again?")).toBeInTheDocument();
    expect(dialog).toHaveTextContent("registers a new client with login.vendor.example.com and forgets the one it has");
    expect(register.mutate).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Register again" }));
    expect(register.mutate).toHaveBeenCalledWith({ kind: "mcp", name: "vendor-tasks" }, expect.anything());
  });

  it("keeps the question open with what refused it", () => {
    register.error = new Error("login.vendor.example.com answered 503");
    show(REGISTERED);
    fireEvent.click(button("Register again")!);
    expect(within(screen.getByRole("dialog")).getByText("login.vendor.example.com answered 503")).toBeInTheDocument();
  });

  it("reads as before for a client entered by hand", () => {
    show(undefined, signedIn);
    expect(button("Register again")).toBeNull();
    expect(screen.getByText("Token:")).toBeInTheDocument();
  });
});
