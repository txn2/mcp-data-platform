import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { IdentityProviderDialog, callbackAddresses, fieldOf } from "./IdentityProviderDialog";

const { calls } = vi.hoisted(() => ({ calls: { set: vi.fn(), remove: vi.fn(), result: { current: null as unknown } } }));
vi.mock("@/api/portal/hooks/applicationIdentity", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/applicationIdentity")>()),
  useSetIdentityProvider: () => ({
    mutate: (v: unknown, o: { onSuccess?: (r: unknown) => void; onError?: (e: unknown) => void }) => {
      calls.set(v);
      const r = calls.result.current as { error?: string } | null;
      if (r && r.error) o.onError?.(new Error(r.error));
      else o.onSuccess?.(r ?? { status: "saved" });
    },
    isPending: false,
  }),
  useRemoveIdentityProvider: () => ({ mutate: calls.remove, isPending: false }),
}));

function detail(): ApplicationDetail {
  return {
    application: {
      id: "app_1", name: "partner", description: "", owner_email: "o@example.com", connection: "", schema: "",
      schema_adopted_version: 0, current_release: 1, created_by: "", created_at: "", updated_at: "", parts: [],
      environments: [
        { name: "dev", release: 1, who_may_release: "anyone", released_only: false, updated_by: "", updated_at: "" },
        { name: "prod", release: 1, who_may_release: "people", released_only: true, updated_by: "", updated_at: "" },
      ],
    },
    site_parts: [{ part_id: "partner-web/dev", release_mode: "linked", serves: 1, step: 0, contract: "", compatible: true }],
    parts: [], current_release: null, pending: [], problems: [], findings: [], releases: [],
  } as ApplicationDetail;
}

describe("IdentityProviderDialog (#2878)", () => {
  beforeEach(() => {
    calls.set.mockReset();
    calls.result.current = null;
  });

  it("reads the field a refusal names", () => {
    expect(fieldOf("issuer: an https address")).toBe("issuer");
    expect(fieldOf("client_secret: not allowed")).toBe("client_secret");
    expect(fieldOf("the provider could not be reached")).toBe("");
  });

  it("lists the callback addresses to register: each site environment of env, and the page origin for the last", () => {
    expect(callbackAddresses(detail(), "dev", "pages.example.net", true)).toEqual(["https://partner-web--dev.pages.example.net/_auth/app/callback"]);
    expect(callbackAddresses(detail(), "prod", "pages.example.net", false)).toEqual(["http://partner.pages.example.net/_auth/app/callback"]);
    expect(callbackAddresses(detail(), "dev", "", true)).toEqual([]);
  });

  it("sends the provider with the secret's name, scopes split and hours in seconds", () => {
    render(<IdentityProviderDialog detail={detail()} env="dev" pagesDomain="pages.example.net" onClose={() => {}} />);
    fireEvent.change(screen.getByLabelText("Issuer"), { target: { value: " https://auth.example.com/realms/staff " } });
    fireEvent.change(screen.getByLabelText("Client ID"), { target: { value: "partner-dev" } });
    fireEvent.change(screen.getByLabelText("Client secret (a stored secret's name)"), { target: { value: "partner-oidc" } });
    fireEvent.change(screen.getByLabelText("Session lasts (hours)"), { target: { value: "2" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(calls.set).toHaveBeenCalledWith(
      expect.objectContaining({
        environment: "dev", issuer: "https://auth.example.com/realms/staff", client_id: "partner-dev", client_secret: "partner-oidc",
        scopes: ["openid", "email", "profile"], session_seconds: 7200, idle_seconds: 3600, require_verified_email: true,
      }),
    );
  });

  it("shows a refusal under the field it names", () => {
    calls.result.current = { error: "client_secret: secret billing may not be used for application sign-in" };
    render(<IdentityProviderDialog detail={detail()} env="dev" pagesDomain="" onClose={() => {}} />);
    fireEvent.change(screen.getByLabelText("Issuer"), { target: { value: "https://auth.example.com" } });
    fireEvent.change(screen.getByLabelText("Client ID"), { target: { value: "c" } });
    fireEvent.change(screen.getByLabelText("Client secret (a stored secret's name)"), { target: { value: "billing" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("secret billing may not be used for application sign-in")).toBeInTheDocument();
  });

  it("says a change waits for approval and links to the request", () => {
    calls.result.current = { status: "awaiting_approval", approval: { id: "apr_1" } };
    const onClose = vi.fn();
    render(<IdentityProviderDialog detail={detail()} env="prod" pagesDomain="" onClose={onClose} />);
    fireEvent.change(screen.getByLabelText("Issuer"), { target: { value: "https://auth.example.com" } });
    fireEvent.change(screen.getByLabelText("Client ID"), { target: { value: "c" } });
    fireEvent.change(screen.getByLabelText("Client secret (a stored secret's name)"), { target: { value: "s" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Waiting for approval")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the request" })).toHaveAttribute("href", "/portal/approvals/apr_1");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("removes an existing provider", () => {
    render(
      <IdentityProviderDialog
        detail={detail()}
        env="dev"
        pagesDomain=""
        current={{
          environment: "dev", issuer: "https://auth.example.com", client_id: "c", client_secret: "s", scopes: ["openid"],
          claim_subject: "sub", claim_email: "email", claim_name: "name", require_verified_email: true, session_seconds: 3600,
          idle_seconds: 600, updated_at: "",
        }}
        onClose={() => {}}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Remove identity provider" }));
    expect(calls.remove).toHaveBeenCalledWith({ environment: "dev" }, expect.anything());
  });
});
