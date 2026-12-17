import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import type { ApplicationSecretsPanel } from "@/api/portal/hooks/applicationSecrets";
import { ApplicationSecrets } from "./ApplicationSecrets";

const { calls, panel } = vi.hoisted(() => ({
  calls: { del: vi.fn(), set: vi.fn() },
  panel: { current: null as ApplicationSecretsPanel | null },
}));
vi.mock("@/api/portal/hooks/applicationSecrets", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/applicationSecrets")>()),
  useApplicationSecrets: () => ({ data: panel.current, error: null }),
  useDeleteApplicationSecret: () => ({ mutate: calls.del, isPending: false }),
  useSetSecretConnections: () => ({ mutate: calls.set, isPending: false }),
}));

function detail(): ApplicationDetail {
  return {
    application: {
      id: "app_1", name: "support", description: "", owner_email: "o@example.com", connection: "", schema: "",
      schema_adopted_version: 0, current_release: 1, created_by: "", created_at: "", updated_at: "", parts: [], environments: [],
    },
    parts: [], current_release: null, pending: [], problems: [], findings: [], releases: [],
  } as unknown as ApplicationDetail;
}

const stored: ApplicationSecretsPanel = {
  prefix: "app/support/",
  connections: ["zendesk-api"],
  secrets: [
    { name: "app/support/ticket-key", secret: "ticket-key", person: "lee@example.com", kind: "value", set_by: "lee@example.com", set_at: "2026-12-16T09:14:00Z" },
    { name: "app/support/ticket-key", secret: "ticket-key", person: "pat@example.com", kind: "value", set_by: "pat@example.com", set_at: "2026-12-12T17:40:00Z" },
    { name: "app/support/sync-token", secret: "sync-token", person: "", kind: "value", set_by: "ana@example.com", set_at: "2026-11-30T11:02:00Z" },
  ],
};

// The Secrets panel on an application's page (#3116, board S1).
describe("ApplicationSecrets", () => {
  beforeEach(() => {
    Object.values(calls).forEach((f) => f.mockReset());
    panel.current = stored;
  });

  it("lists who set each secret and whom it is for, never a value", () => {
    render(<ApplicationSecrets detail={detail()} canEdit />);
    expect(document.body.textContent).toContain(
      "Names start with app/support/ and may be sent only through zendesk-api. Values are never shown.",
    );
    const table = screen.getByTestId("application-secrets");
    expect(within(table).getByText("app/support/ticket-key/lee@example.com")).toBeTruthy();
    expect(within(table).getByText("For pat@example.com")).toBeTruthy();
    expect(within(table).getByText("The application")).toBeTruthy();
    expect(within(table).getAllByText("zendesk-api")).toHaveLength(3);
  });

  it("deletes one person's secret after saying what fails", () => {
    calls.del.mockImplementation((_v: unknown, o: { onSuccess?: () => void }) => o.onSuccess?.());
    render(<ApplicationSecrets detail={detail()} canEdit />);
    fireEvent.click(screen.getByRole("button", { name: "Delete app/support/ticket-key/pat@example.com" }));
    expect(screen.getByText("Delete app/support/ticket-key/pat@example.com?")).toBeTruthy();
    expect(screen.getByText("Runs for pat@example.com that use it fail until they enter it again.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Delete secret" }));
    expect(calls.del).toHaveBeenCalledWith({ secret: "ticket-key", person: "pat@example.com" }, expect.anything());
  });

  it("says why a delete failed", () => {
    calls.del.mockImplementation((_v: unknown, o: { onError?: (e: Error) => void }) => o.onError?.(new Error("no such secret")));
    render(<ApplicationSecrets detail={detail()} canEdit />);
    fireEvent.click(screen.getByRole("button", { name: "Delete app/support/sync-token" }));
    expect(screen.getByText("Runs that use it fail until it is stored again.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Delete secret" }));
    expect(screen.getByText("no such secret")).toBeTruthy();
  });

  it("shows the empty state and the connections it may use", () => {
    panel.current = { prefix: "app/support/", connections: [], secrets: [] };
    calls.set.mockImplementation((_v: unknown, o: { onError?: (e: Error) => void }) => o.onError?.(new Error("there is no connection")));
    render(<ApplicationSecrets detail={detail()} canEdit />);
    expect(screen.getByText("No secrets stored yet. The application stores one when a person enters it in one of its forms.")).toBeTruthy();
    expect(document.body.textContent).toContain("No connection is chosen yet, so the application cannot store one.");
    fireEvent.click(screen.getByRole("button", { name: "Connections" }));
    fireEvent.change(screen.getByLabelText("Connections"), { target: { value: "zendesk-api, github ," } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(calls.set).toHaveBeenCalledWith({ connections: ["zendesk-api", "github"] }, expect.anything());
    expect(screen.getByText("there is no connection")).toBeTruthy();
  });

  it("is shown to nobody who may not edit the application", () => {
    const { container } = render(<ApplicationSecrets detail={detail()} canEdit={false} />);
    expect(container.textContent).toBe("");
  });
});
