import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { mockPeople } from "@/mocks/data/people";
import type { PersonDetail, RoleCheck } from "@/api/admin/types";

// Admin > Users > a person > Roles (#2902): the card, the check before a role
// is added, and the refusals, with the hooks answering from the fixture.

const h = vi.hoisted(() => ({
  person: undefined as unknown,
  addRole: vi.fn(),
  removeRole: vi.fn(),
  removeError: null as unknown,
  check: (_role: string): unknown => undefined,
}));

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  const mutation = (fn: () => unknown, err: () => unknown = () => null) => () => ({ mutate: fn, isPending: false, error: err() });
  return {
    ...actual,
    usePerson: () => ({ data: h.person, isLoading: false, error: null }),
    usePersonAccess: () => ({ data: undefined, isLoading: true, error: null }),
    usePersonas: () => ({ data: { personas: [] } }),
    useAddRole: mutation(h.addRole),
    useRemoveRole: mutation(h.removeRole, () => h.removeError),
    useRoleCheck: (_email: string, role: string) => ({ data: role ? h.check(role) : undefined, error: null }),
    useAssignPersonas: mutation(vi.fn()),
    useAddAddress: mutation(vi.fn()),
    useAddressCheck: () => ({ data: undefined, error: null }),
    useSetNoAccess: mutation(vi.fn()),
    useReturnToIdentityProvider: mutation(vi.fn()),
    useMakePrimary: mutation(vi.fn()),
    useRemoveAddress: mutation(vi.fn()),
  };
});

import { PersonPage } from "./PersonPage";
import { automationsLine, noPersonaLine, refusedRoleText } from "./PersonRoles";

const byEmail = (e: string) => structuredClone(mockPeople.find((p) => p.email === e)!) as PersonDetail;
const lastOf = (els: HTMLElement[]) => els[els.length - 1]!;
const addButton = () => lastOf(screen.getAllByRole("button", { name: "Add role" })) as HTMLButtonElement;

function open(person: PersonDetail) {
  h.person = person;
  render(<PersonPage email={person.email} onBack={vi.fn()} />);
}

function check(over: Partial<RoleCheck>): (role: string) => RoleCheck {
  return (role) => ({ role, personas: [], personas_assigned: false, unverified_address: false, persona_folders: [], automations: [], ...over });
}

beforeEach(() => {
  h.removeError = null;
  vi.clearAllMocks();
});
afterEach(cleanup);

describe("the Roles card", () => {
  it("lists the assigned roles and the identity provider's, which apply beside assigned personas (#3561)", () => {
    open(byEmail("david.park@example.com"));
    const card = screen.getByTestId("roles-card");
    expect(card.textContent).toContain("finance-reports");
    expect(card.textContent).toContain("Added by lisa.chang@example.com");
    expect(card.textContent).toContain("David presents these on every request.");
    const idp = screen.getByTestId("idp-roles");
    expect(idp.textContent).toContain("dp_inventory");
    expect(idp.textContent).toContain("From the identity provider");
    expect(screen.queryByText("Not applied")).toBeNull();
  });

  it("lists the identity provider's roles as applied for a person whose personas come from them", () => {
    open(byEmail("sarah.chen@example.com"));
    expect(screen.getByText("No roles assigned here.")).toBeTruthy();
    const idp = screen.getByTestId("idp-roles");
    expect(idp.textContent).toContain("dp_engineer");
    expect(idp.textContent).toContain("From the identity provider");
    expect(idp.textContent).toContain("seen again at Sarah's next sign-in");
  });

  it("says roles added here do not apply to an unverified address", () => {
    const amanda = byEmail("amanda.lee@example.com");
    amanda.assigned_roles = [{ role: "finance-reports", assigned_by: "lisa.chang@example.com" }];
    open(amanda);
    const card = screen.getByTestId("roles-card");
    expect(card.textContent).toContain("Not applied");
    expect(card.textContent).toContain("Roles added here apply once the identity provider says amanda.lee@example.com is verified.");
  });

  it("says a person at No access presents no roles", () => {
    open(byEmail("emily.watson@example.com"));
    expect(screen.getByTestId("roles-card").textContent).toContain("Emily is set to No access, so they present no roles.");
  });
});

describe("adding a role", () => {
  it("names the automations and why no persona is added, then adds", async () => {
    h.check = check({ personas_assigned: true, automations: ["Month-end export", "Ledger check"], persona_folders: [{ name: "finance-executive", display_name: "Finance Executive" }] });
    open(byEmail("david.park@example.com"));
    fireEvent.click(screen.getByRole("button", { name: "Add role" }));
    expect(addButton().disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Role"), { target: { value: " finance-close " } });
    expect(screen.getByTestId("role-checking")).toBeTruthy();
    const reaches = await screen.findByTestId("role-reaches");
    expect(reaches.textContent).toContain("2 automations shared with this role: Month-end export, Ledger check");
    expect(reaches.textContent).toContain("No persona is added: Finance Executive lists this role, and David already holds it or one with a higher priority.");
    expect(reaches.textContent).toContain("Opens the Finance Executive persona folder and prompts");
    expect(reaches.textContent).toContain("Keys bound to David that carry no roles of their own get it too.");
    expect(addButton().disabled).toBe(false);
    fireEvent.click(addButton());
    expect(h.addRole).toHaveBeenCalledWith({ email: "david.park@example.com", role: "finance-close" }, expect.anything());
  });

  it("says when a role gives a person whose personas come from roles a persona", async () => {
    h.check = check({ personas: [{ name: "inventory-analyst", display_name: "Inventory Analyst" }], automations: ["Weekly pipeline"] });
    open(byEmail("kevin.wilson@example.com"));
    fireEvent.click(screen.getByRole("button", { name: "Add role" }));
    fireEvent.change(screen.getByLabelText("Role"), { target: { value: "dp_inventory" } });
    const gives = await screen.findByTestId("role-gives-persona");
    expect(gives.textContent).toContain("This role gives Kevin a persona");
    expect(gives.textContent).toContain("Kevin holds Inventory Analyst from their next request.");
    expect(gives.textContent).toContain("1 automation shared with this role: Weekly pipeline");
  });

  it("refuses the reserved prefix before Add", async () => {
    h.check = (role) => ({ role, personas: [], personas_assigned: true, persona_folders: [], automations: [], refused: { code: "reserved_role", detail: "reserved" } });
    open(byEmail("david.park@example.com"));
    fireEvent.click(screen.getByRole("button", { name: "Add role" }));
    fireEvent.change(screen.getByLabelText("Role"), { target: { value: "platform-persona:admin" } });
    const refused = await screen.findByTestId("role-refused");
    expect(refused.textContent).toContain("This role can't be added");
    expect(refused.textContent).toContain("To give David a persona, use Manage personas.");
    expect(addButton().disabled).toBe(true);
  });
});

describe("removing a role", () => {
  it("confirms, then removes", () => {
    open(byEmail("david.park@example.com"));
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(screen.getByText("Remove finance-reports from David Park?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Remove role" }));
    expect(h.removeRole).toHaveBeenCalledWith({ email: "david.park@example.com", role: "finance-reports" }, expect.anything());
  });

  it("shows the last-administrator refusal with only Close", async () => {
    h.removeError = new Error("this is the only person who can reach Administrator; give Administrator to someone else first");
    open(byEmail("david.park@example.com"));
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(screen.getByTestId("role-remove-refused").textContent).toContain("This role can't be removed"));
    expect(screen.getByTestId("role-remove-refused").textContent).toContain("give Administrator to someone else first.");
    expect(screen.getAllByRole("button", { name: "Close" }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Remove role" })).toBeNull();
  });
});

describe("the words", () => {
  it("name the automations a role reaches", () => {
    expect(automationsLine([])).toBe("No automation is shared with this role.");
    expect(automationsLine(["A"])).toBe("1 automation shared with this role: A");
  });

  it("say why a role adds no persona", () => {
    const c = check({ persona_folders: [{ name: "a", display_name: "A" }, { name: "b", display_name: "" }] })("r");
    expect(noPersonaLine({ ...c, persona_folders: [] }, "Dana")).toBe("No persona lists this role.");
    expect(noPersonaLine({ ...c, unverified_address: true }, "Dana")).toBe("No persona yet: A and b list this role, and nothing added here applies to an unverified address.");
  });

  it("say why a role can't be added", () => {
    const base = { personas: [], personas_assigned: false, unverified_address: false, persona_folders: [], automations: [] };
    expect(refusedRoleText({ ...base, role: "two words", refused: { code: "role_shape", detail: "x" } }, "Dana")).toContain("1 to 128 letters");
    expect(refusedRoleText({ ...base, role: "ok", refused: { code: "other", detail: "something else" } }, "Dana")).toBe("Something else.");
  });
});
