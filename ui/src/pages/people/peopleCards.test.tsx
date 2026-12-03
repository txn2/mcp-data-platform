import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

// Settings > Personas, the person's own addresses, a persona's People
// section and a person's access report (#2269, #2882, #2883).

const h = vi.hoisted(() => ({
  settings: { combine: "priority" } as unknown,
  preview: undefined as unknown,
  previewAsked: "",
  putSettings: vi.fn(),
  account: undefined as unknown,
  notify: vi.fn(),
  personaPeople: undefined as unknown,
  access: undefined as unknown,
}));

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  return {
    ...actual,
    usePersonasSettings: () => ({ data: h.settings, isLoading: false }),
    useCombinePreview: (mode: string, enabled: boolean) => {
      if (enabled) h.previewAsked = mode;
      return { data: enabled ? h.preview : undefined, isLoading: false };
    },
    usePutPersonasSettings: () => ({ mutate: h.putSettings, isPending: false, error: null }),
    useAccount: () => ({ data: h.account }),
    useChooseNotifyTo: () => ({ mutate: h.notify, isPending: false, error: null }),
    usePersonaPeople: () => ({ data: h.personaPeople, isLoading: false, error: null }),
    usePersonAccess: () => ({ data: h.access, isLoading: false, error: null }),
  };
});

import { PersonasSettingsCard } from "@/pages/settings/PersonasSettingsCard";
import { YourAddressesCard } from "@/pages/settings/YourAddressesCard";
import { PeopleSection } from "@/pages/settings/persona/PeopleSection";
import { AccessReportView } from "./AccessReportView";

beforeEach(() => vi.clearAllMocks());
afterEach(cleanup);

describe("Settings > Personas", () => {
  it("shows who switching to combine changes before it is saved", () => {
    h.preview = {
      combine: "all",
      changes: [
        { email: "sarah.chen@example.com", name: "Sarah Chen", personas: ["data-engineer", "inventory-analyst"], gains_connections: ["inventory-api"], loses_connections: [], gains_tools: 4, loses_tools: 0 },
      ],
    };
    render(<PersonasSettingsCard isReadOnly={false} />);
    expect((screen.getByRole("button", { name: "Switch to combine" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("radio", { name: /Combine every persona/ }));
    expect(h.previewAsked).toBe("all");
    expect(screen.getByText("1 person")).toBeTruthy();
    expect(screen.getByText("inventory-api, 4 tools")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Switch to combine" }));
    expect(h.putSettings).toHaveBeenCalledWith("all", expect.anything());
  });

  it("says when a switch changes no one", () => {
    h.settings = { combine: "all" };
    h.preview = { combine: "priority", changes: [] };
    render(<PersonasSettingsCard isReadOnly={false} />);
    fireEvent.click(screen.getByRole("radio", { name: /highest priority/ }));
    expect(screen.getByText(/changes no one's access/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Switch to highest priority" })).toBeTruthy();
  });
});

describe("your addresses", () => {
  it("lists the addresses and saves where notifications go", () => {
    h.account = {
      email: "dana@example.com",
      primary_email: "dana@example.com",
      personas: [],
      source: "identity_provider",
      addresses: [{ address: "dana.reyes@example.com", added_at: "2025-12-01T09:00:00Z" }],
      notify_to: "",
    };
    render(<YourAddressesCard />);
    expect(screen.getByText("Primary")).toBeTruthy();
    expect(screen.getByText(/Added by an administrator on/)).toBeTruthy();
    fireEvent.click(screen.getByRole("radio", { name: "dana.reyes@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(h.notify).toHaveBeenCalledWith("dana.reyes@example.com");
  });

  it("offers no choice to someone with one address", () => {
    h.account = { email: "a@example.com", primary_email: "a@example.com", personas: [], source: "assigned", addresses: [], notify_to: "" };
    render(<YourAddressesCard />);
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.getByText("Only an administrator adds or removes addresses.")).toBeTruthy();
  });
});

describe("a persona's People section", () => {
  it("names who it is assigned to, the roles that give it, and who holds it with another", () => {
    h.personaPeople = {
      persona: "inventory-analyst",
      assigned: ["marcus.johnson@example.com"],
      roles: ["dp_inventory"],
      signed_in_with: 1,
      held_with: [{ email: "sarah.chen@example.com", also: ["data-engineer"] }],
    };
    render(<PeopleSection name="inventory-analyst" />);
    expect(screen.getByText("marcus.johnson@example.com")).toBeTruthy();
    expect(screen.getByText(/1 person signed in with it last/)).toBeTruthy();
    expect(screen.getByText("sarah.chen@example.com")).toBeTruthy();
    expect(screen.getByText("Changing this persona changes their access too.")).toBeTruthy();
  });
});

describe("a person's access", () => {
  it("says which persona grants each row, why the others do not, and a split call", () => {
    h.access = {
      email: "sarah.chen@example.com",
      personas: [
        { name: "data-engineer", display_name: "Data Engineer" },
        { name: "inventory-analyst", display_name: "Inventory Analyst" },
      ],
      combined: true,
      tools: [
        { name: "trino_query", granted_by: ["data-engineer"], rule: "allow trino_*", not_granted: [] },
        { name: "manage_site", granted_by: [], not_granted: [{ persona: "data-engineer", why: "denies" }, { persona: "inventory-analyst", why: "not_allowed" }] },
      ],
      connections: [{ name: "erp", granted_by: [], not_granted: [] }],
      portal: [{ area: "Knowledge", level: "Read", granted_by: ["inventory-analyst"] }],
      split: { tool: "trino_query", connection: "inventory-api", tool_from: "data-engineer", connection_from: "inventory-analyst" },
    };
    render(<AccessReportView email="sarah.chen@example.com" name="Sarah" />);
    expect(screen.getByText(/Data Engineer and Inventory Analyst, combined/)).toBeTruthy();
    expect(screen.getByText(/Data Engineer has the tool and Inventory Analyst has the connection/)).toBeTruthy();
    expect(screen.getByText("Data Engineer denies it, Inventory Analyst doesn't allow it")).toBeTruthy();
    expect(screen.getByText("Not reachable")).toBeTruthy();
    expect(screen.getByText("No persona allows it")).toBeTruthy();
  });
});
