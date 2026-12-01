import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import type { ApplicationSession } from "@/api/portal/hooks/applicationIdentity";
import { SessionsDialog, endsAt, shortSubject } from "./SessionsDialog";

const { state } = vi.hoisted(() => ({ state: { sessions: [] as unknown[], end: vi.fn() } }));
vi.mock("@/api/portal/hooks/applicationIdentity", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/applicationIdentity")>()),
  useApplicationSessions: () => ({ data: { sessions: state.sessions }, error: null, isLoading: false }),
  useEndSessions: () => ({ mutate: state.end, isPending: false }),
}));

const detail = { application: { id: "app_1", name: "partner" } } as unknown as ApplicationDetail;

function session(over: Partial<ApplicationSession>): ApplicationSession {
  return {
    id: "as_1", environment: "dev", issuer: "https://auth.example.com", subject: "8f1c9d2e-aaaa-bbbb-cccc-1234a20e",
    email: "dana@example.com", email_verified: true, name: "Dana Ortiz", claims: {}, created_at: "2026-11-30T09:00:00Z",
    last_seen_at: "2026-11-30T10:00:00Z", expires_at: "2026-11-30T17:00:00Z", idle_seconds: 3600, ...over,
  };
}

describe("SessionsDialog (#2878)", () => {
  beforeEach(() => state.end.mockReset());

  it("ends at the idle end when it comes before the expiry", () => {
    expect(endsAt(session({}))).toEqual({ at: "2026-11-30T11:00:00.000Z", idle: true });
    expect(endsAt(session({ idle_seconds: 36000 }))).toEqual({ at: "2026-11-30T17:00:00.000Z", idle: false });
    expect(shortSubject("8f1c9d2e-aaaa-bbbb-cccc-1234a20e")).toBe("8f1c…a20e");
    expect(shortSubject("short")).toBe("short");
  });

  it("lists who is signed in and ends one", () => {
    state.sessions = [session({})];
    render(<SessionsDialog detail={detail} env="dev" issuer="auth.example.com" onClose={() => {}} />);
    expect(screen.getByText("Dana Ortiz")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "End Dana Ortiz's session" }));
    expect(state.end).toHaveBeenCalledWith({ environment: "dev", id: "as_1" }, expect.anything());
  });

  it("asks before ending every session", () => {
    state.sessions = [session({}), session({ id: "as_2", name: "Lee Park" })];
    render(<SessionsDialog detail={detail} env="dev" issuer="auth.example.com" onClose={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "End all sessions" }));
    expect(screen.getByText("End all 2 sessions in dev?")).toBeInTheDocument();
    const buttons = screen.getAllByRole("button", { name: "End all sessions" });
    fireEvent.click(buttons[buttons.length - 1]!);
    expect(state.end).toHaveBeenCalledWith({ environment: "dev", id: undefined }, expect.anything());
  });

  it("says no one is signed in", () => {
    state.sessions = [];
    render(<SessionsDialog detail={detail} env="stage" issuer="auth.example.com" onClose={() => {}} />);
    expect(screen.getByText("No one is signed in to stage")).toBeInTheDocument();
  });
});
