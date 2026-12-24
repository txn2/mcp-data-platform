import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";
import type { AuditEvent } from "@/api/admin/types";

// The external mark (#2290) wherever people are chosen or listed: the share
// picker, Admin > Users and the audit drawer.

const { directory, personas } = vi.hoisted(() => ({
  directory: { users: [] as { email: string; first_name?: string; confirmed: boolean; external?: boolean }[] },
  personas: { list: [] as { name: string; external?: boolean }[] },
}));

vi.mock("@/api/portal/hooks", () => ({
  useDirectoryUsers: () => ({ data: { users: directory.users, total: directory.users.length } }),
}));
vi.mock("@/api/admin/hooks", () => ({
  useToolSchemas: () => ({ data: { schemas: {} } }),
  usePersonas: (enabled: boolean) => ({ data: enabled ? { personas: personas.list } : undefined }),
}));

import { UserPicker } from "./UserPicker";
import { PersonaChips } from "@/pages/people/PersonaChips";
import { EventDrawer } from "./EventDrawer";

afterEach(cleanup);

describe("the share picker", () => {
  it("marks each person outside the organization", () => {
    directory.users = [
      { email: "dana@client-a.example.com", first_name: "Dana", confirmed: true, external: true },
      { email: "ann@example.com", first_name: "Ann", confirmed: true },
    ];
    render(<UserPicker value="" onChange={vi.fn()} />);
    fireEvent.click(screen.getByRole("combobox"));
    const options = screen.getAllByRole("option");
    expect(within(options[0]!).getByText("External")).toBeTruthy();
    expect(within(options[1]!).queryByText("External")).toBeNull();
  });
});

describe("Admin > Users", () => {
  it("marks an external persona beside it, and nobody else", () => {
    render(<PersonaChips personas={[{ name: "client-a", display_name: "Client A", external: true }, { name: "staff", display_name: "Staff" }]} />);
    expect(screen.getByText("Client A")).toBeTruthy();
    expect(screen.getAllByText("External")).toHaveLength(1);
  });

  it("shows None for someone whose roles resolve to no persona", () => {
    render(<PersonaChips personas={[]} />);
    expect(screen.getByText("None")).toBeTruthy();
  });
});

function event(persona: string): AuditEvent {
  return { id: "e", timestamp: "2026-10-24T10:00:00Z", user_id: "u", user_email: "u@example.com", persona, tool_name: "fetch", toolkit_kind: "search", toolkit_name: "search", success: true, duration_ms: 1, response_chars: 1, request_chars: 1, content_blocks: 1, parameters: {} } as AuditEvent;
}

describe("the audit drawer", () => {
  it("marks an external persona", () => {
    personas.list = [{ name: "client-a", external: true }, { name: "staff" }];
    render(<EventDrawer event={event("client-a")} onClose={vi.fn()} />);
    expect(screen.getByText("External")).toBeTruthy();
  });

  it("marks no internal persona, and reads no persona list on a user's surface", () => {
    personas.list = [{ name: "client-a", external: true }];
    render(<EventDrawer event={event("staff")} onClose={vi.fn()} />);
    expect(screen.queryByText("External")).toBeNull();
    cleanup();
    render(<EventDrawer event={event("client-a")} onClose={vi.fn()} replayable={false} />);
    expect(screen.queryByText("External")).toBeNull();
  });

  it("lists every persona held, the one that allowed the call, and the address signed in through (#2882, #2883)", () => {
    personas.list = [];
    const e = { ...event("sales"), personas: ["sales", "support"], allowed_by: "support", signed_in_email: "dr@example.com" };
    render(<EventDrawer event={e} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Show technical details" }));
    expect(screen.getByText("sales, support")).toBeTruthy();
    expect(screen.getByText("Allowed by support")).toBeTruthy();
    expect(screen.getByText("Signed in as dr@example.com")).toBeTruthy();
  });
});
