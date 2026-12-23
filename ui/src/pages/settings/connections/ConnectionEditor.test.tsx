import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ form: {} as Record<string, unknown> }));

vi.mock("@/api/admin/hooks", () => ({
  useConnectionKindKeys: () => ({ data: ["endpoint", "auth_mode", "credential", "oauth_token_url", "oauth_client_id"] }),
}));
vi.mock("./useConnectionForm", () => ({ useConnectionForm: () => h.form }));
vi.mock("./GatewayConfigForm", () => ({ GatewayConfigForm: ({ endpointRefused }: { endpointRefused?: boolean }) => <div>{endpointRefused && "endpoint marked"}</div> }));
vi.mock("@/components/MarkdownEditor", () => ({ MarkdownEditor: () => <div /> }));

import { ConnectionEditor } from "./ConnectionEditor";

const base = {
  isCreate: false, kind: "mcp", setKind: vi.fn(), name: "vendor-tools", setName: vi.fn(), nameValid: true,
  description: "", setDescription: vi.fn(), updateConfig: vi.fn(), isConfigValid: true, saveSuccess: false,
  saveError: null, saveRefusal: null, saveWarnings: [], handleSave: vi.fn(), isPending: false,
};

function show(form: Record<string, unknown>) {
  h.form = { ...base, ...form };
  render(<ConnectionEditor connection={null} onSave={vi.fn()} onCancel={vi.fn()} onDirtyChange={vi.fn()} />);
}

describe("ConnectionEditor keys (#3248)", () => {
  it("names a key the kind does not read, and the one it was meant as", () => {
    show({ configObj: { endpoint: "https://tools.example.com/mcp", end_point: "tok-SECRET" }, saveWarnings: ['"end_point" is not a key the mcp kind reads'] });
    expect(screen.getByRole("alert").textContent).toContain("Saved. end_point is not a key mcp connections read, so it was stored and ignored. Did you mean endpoint?");
    expect(screen.getByTestId("ignored-keys").textContent).toContain("Ignored");
    expect(document.body.textContent).not.toContain("tok-SECRET");
    expect(document.body.textContent).toContain("GET /api/v1/admin/connection-kinds/mcp");
  });

  it("lists every missing key a refusal names and the schema route", () => {
    show({
      configObj: { auth_mode: "oauth" },
      saveError: "invalid connection config: validating mcp config: gateway: endpoint is required; oauth_token_url is required; oauth_client_id is required. GET /api/v1/admin/connection-kinds/mcp lists every key this kind's config takes.",
    });
    expect(screen.getByRole("alert").textContent).toBe(
      "Not saved. Missing: endpoint, oauth_token_url, oauth_client_id. The keys an mcp connection takes are listed by GET /api/v1/admin/connection-kinds/mcp.",
    );
    expect(screen.queryByTestId("ignored-keys")).toBeNull();
  });

  it("shows any other refusal as it was written", () => {
    show({ configObj: {}, saveError: "failed to save connection instance" });
    expect(screen.getByRole("alert").textContent).toBe("failed to save connection instance");
  });
});

describe("ConnectionEditor registration refusals (#3249)", () => {
  it.each([
    ["registration-not-offered", "This server does not register clients by itself", true],
    ["registration-not-trusted", "The server's sign-in details can't be trusted", false],
    ["registration-failed", "The platform could not register with this server", false],
  ])("titles %s and keeps the server's own sentence", (saveRefusal, title, marked) => {
    show({ configObj: {}, saveError: "mcp.vendor.example.com answered 503.", saveRefusal });
    expect(screen.getByRole("alert").textContent).toBe(`${title}mcp.vendor.example.com answered 503.`);
    expect(screen.queryByText("endpoint marked") !== null).toBe(marked);
  });
});
