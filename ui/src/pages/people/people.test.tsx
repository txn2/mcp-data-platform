import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { mockPeople } from "@/mocks/data/people";
import type { PersonDetail } from "@/api/admin/types";

// Admin > Users (#2269, #2882, #2883): the list, a person's page and the
// dialogs it opens, with the hooks answering from the People fixture.

const h = vi.hoisted(() => ({
  filter: "",
  people: [] as unknown[],
  person: undefined as unknown,
  assign: vi.fn(),
  assignError: null as unknown,
  addAddress: vi.fn(),
  addAddressError: null as unknown,
  noAccess: vi.fn(),
  ret: vi.fn(),
  primary: vi.fn(),
}));

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  const mutation = (fn: () => unknown, err: () => unknown = () => null) => () => ({
    mutate: fn,
    isPending: false,
    error: err(),
  });
  return {
    ...actual,
    usePeople: (filter: string) => {
      h.filter = filter;
      const people = h.people as PersonDetail[];
      return {
        data: {
          people,
          total: people.length,
          combine: "all",
          counts: { all: 6, assigned: 2, identity_provider: 3, not_signed_in: 1, no_access: 1 },
        },
        isLoading: false,
        error: null,
      };
    },
    usePerson: () => ({ data: h.person, isLoading: false, error: null }),
    usePersonAccess: () => ({ data: undefined, isLoading: true, error: null }),
    usePersonas: () => ({
      data: {
        personas: [
          { name: "admin", display_name: "Administrator" },
          { name: "data-engineer", display_name: "Data Engineer" },
          { name: "partner", display_name: "Partner", external: true },
        ],
      },
    }),
    useAssignPersonas: mutation(h.assign, () => h.assignError),
    useAddAddress: mutation(h.addAddress, () => h.addAddressError),
    useSetNoAccess: mutation(h.noAccess),
    useReturnToIdentityProvider: mutation(h.ret),
    useMakePrimary: mutation(h.primary),
    useRemoveAddress: mutation(vi.fn()),
    useAddPerson: mutation(vi.fn()),
  };
});

import { PeoplePage } from "./PeoplePage";
import { PersonPage } from "./PersonPage";
import { PeopleRefusal } from "@/api/admin/hooks";
import { comesFrom, lastSignIn, seenLines } from "./peopleText";

const lastOf = (els: HTMLElement[]) => els[els.length - 1]!;
const byEmail = (e: string) => mockPeople.find((p) => p.email === e)!;

beforeEach(() => {
  h.people = mockPeople;
  h.assignError = null;
  h.addAddressError = null;
  vi.clearAllMocks();
});
afterEach(cleanup);

describe("the Users list", () => {
  it("shows each person's personas and where they come from", () => {
    const nav = vi.fn();
    render(<PeoplePage onNavigate={nav} />);
    const sarah = screen.getByText("Sarah Chen").closest("tr")!;
    expect(within(sarah).getByText("Data Engineer")).toBeTruthy();
    expect(within(sarah).getByText("Inventory Analyst")).toBeTruthy();
    expect(within(sarah).getByText("Also s.chen@example.com")).toBeTruthy();
    expect(within(sarah).getByText(/Identity provider roles dp_engineer, dp_inventory/)).toBeTruthy();

    const david = screen.getByText("David Park").closest("tr")!;
    expect(within(david).getByText("Assigned in the platform")).toBeTruthy();
    const marcus = screen.getByText("Marcus Johnson").closest("tr")!;
    expect(within(marcus).getByText("Not signed in yet")).toBeTruthy();
    const emily = screen.getByText("Emily Watson").closest("tr")!;
    expect(within(emily).getByText("No access")).toBeTruthy();
    expect(within(emily).getByText(/Set by lisa.chang@example.com/)).toBeTruthy();
    const kevin = screen.getByText("Kevin Wilson").closest("tr")!;
    expect(within(kevin).getByText("Identity provider roles grant no persona")).toBeTruthy();

    fireEvent.click(within(sarah).getByRole("button", { name: "Open" }));
    expect(nav).toHaveBeenCalledWith("/admin/users/sarah.chen%40example.com");
  });

  it("filters with a count beside each choice, and says how personas combine", () => {
    const nav = vi.fn();
    render(<PeoplePage onNavigate={nav} />);
    fireEvent.click(screen.getByRole("button", { name: /No access 1/ }));
    expect(h.filter).toBe("no_access");
    expect(screen.getByRole("button", { name: /No access 1/ }).getAttribute("aria-pressed")).toBe("true");
    expect(screen.getByText(/a person holds every persona their roles grant/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Change in Settings/ }));
    expect(nav).toHaveBeenCalledWith("/admin/settings/personas");
  });

  it("says when no one matches", () => {
    h.people = [];
    render(<PeoplePage onNavigate={vi.fn()} />);
    expect(screen.getByText("No one yet")).toBeTruthy();
  });
});

describe("a person's page", () => {
  it("names where personas come from, the addresses, and No access", () => {
    h.person = byEmail("sarah.chen@example.com");
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    expect(screen.getByText(/dp_engineer gives Data Engineer, dp_inventory gives Inventory Analyst/)).toBeTruthy();
    expect(screen.getByText("Primary")).toBeTruthy();
    expect(screen.getByText(/Added by lisa.chang@example.com/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Return to identity provider roles" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Set to No access" }));
    expect(screen.getByText("Set Sarah Chen to No access?")).toBeTruthy();
    expect(screen.getByText("Keys bound to Sarah stop working.")).toBeTruthy();
  });

  it("makes an alias primary after saying what stays", () => {
    h.person = byEmail("sarah.chen@example.com");
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Make primary" }));
    expect(screen.getByText(/sarah.chen@example.com stays, as an address that signs in/)).toBeTruthy();
    fireEvent.click(lastOf(screen.getAllByRole("button", { name: "Make primary" })));
    expect(h.primary).toHaveBeenCalledWith(
      { email: "sarah.chen@example.com", address: "s.chen@example.com" },
      expect.anything(),
    );
  });

  it("returns an assigned person to identity provider roles, naming what they get", () => {
    h.person = byEmail("david.park@example.com");
    render(<PersonPage email="david.park@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Return to identity provider roles" }));
    expect(screen.getByText(/which gives Inventory Analyst/)).toBeTruthy();
  });

  it("warns that saving assigns personas, and keeps external personas out", () => {
    h.person = byEmail("sarah.chen@example.com");
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Manage personas" }));
    expect(screen.getByText("Saving assigns these personas in the platform")).toBeTruthy();
    expect(screen.getByText("External personas come only from identity provider roles.")).toBeTruthy();
    expect((screen.getByRole("checkbox", { name: /Partner/ }) as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(h.assign).toHaveBeenCalledWith(
      { email: "sarah.chen@example.com", personas: ["data-engineer", "inventory-analyst"] },
      expect.anything(),
    );
  });

  it("shows the last-administrator refusal and holds Save until the choice changes", () => {
    h.person = byEmail("lisa.chang@example.com");
    h.assignError = new PeopleRefusal(409, "last_administrator", "this is the only person who can reach Administrator; give Administrator to someone else first");
    h.assign.mockImplementation((_v, opts: { onError: () => void }) => opts.onError());
    render(<PersonPage email="lisa.chang@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Manage personas" }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Administrator/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Data Engineer/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Can't remove the administrator persona")).toBeTruthy();
    expect(screen.getByText(/This is the only person who can reach Administrator/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("refuses an address the platform has seen, listing what was found", () => {
    h.person = byEmail("sarah.chen@example.com");
    h.addAddressError = new PeopleRefusal(409, "address_seen", "this address is already known to the platform, so it can't be added", {
      person: true, signed_in: true, last_seen_at: "2025-01-12T10:00:00Z", alias: false, primary: false, bound_keys: 1, shares: 2,
    });
    h.addAddress.mockImplementation((_v, opts: { onError: () => void }) => opts.onError());
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Add address" }));
    expect(screen.getByText("This address signs in as Sarah")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "lisa.chang@example.com" } });
    fireEvent.click(lastOf(screen.getAllByRole("button", { name: "Add address" })));
    expect(screen.getByText("This address is already known to the platform, so it can't be added.")).toBeTruthy();
    expect(screen.getByText("A key is bound to it.")).toBeTruthy();
    expect(screen.getByText("It is the recipient of 2 active shares.")).toBeTruthy();
  });
});

describe("the words", () => {
  it("say when someone last signed in", () => {
    const now = new Date("2025-01-28T18:00:00Z");
    expect(lastSignIn(undefined, now)).toBe("Not signed in yet");
    expect(lastSignIn("2025-01-28T17:59:30Z", now)).toBe("Just now");
    expect(lastSignIn("2025-01-28T17:30:00Z", now)).toBe("30 minutes ago");
    expect(lastSignIn("2025-01-28T16:00:00Z", now)).toBe("2 hours ago");
    expect(lastSignIn("2025-01-27T12:00:00Z", now)).toBe("Yesterday");
    expect(lastSignIn("2025-01-25T12:00:00Z", now)).toBe("3 days ago");
  });

  it("say where personas come from in every state", () => {
    expect(comesFrom({ ...byEmail("kevin.wilson@example.com"), identity_provider_roles: [], signed_in: false })).toBe(
      "No identity provider roles yet",
    );
    expect(comesFrom({ ...byEmail("kevin.wilson@example.com"), identity_provider_roles: [] })).toBe(
      "Identity provider sent no roles",
    );
    expect(comesFrom({ ...byEmail("emily.watson@example.com"), no_access: { by: "" } })).toBe("Set by an administrator");
  });

  it("say what was found for a refused address", () => {
    expect(seenLines({ person: false, signed_in: true, alias: true, primary: true, bound_keys: 2, shares: 1 })).toEqual([
      "It already signs in as someone.",
      "It is someone's primary address.",
      "It has signed in.",
      "2 keys are bound to it.",
      "It is the recipient of 1 active share.",
    ]);
  });
});
