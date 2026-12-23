import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
  check: (_address: string): unknown => undefined,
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
    useAddressCheck: (_email: string, address: string) => ({ data: address ? h.check(address) : undefined, error: null }),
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
import { comesFrom, lastSignIn, nameList, removeAssignedText, seenLines } from "./peopleText";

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
    expect(within(david).getByText("Identity provider and assigned here")).toBeTruthy();
    const amanda = screen.getByText("Amanda Lee").closest("tr")!;
    expect(within(amanda).getByText("Identity provider. 2 assigned, not applied: address not verified")).toBeTruthy();
    const marcus = screen.getByText("Marcus Johnson").closest("tr")!;
    expect(within(marcus).getByText("Assigned here")).toBeTruthy();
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
    const card = screen.getByTestId("personas-card");
    expect(within(card).getByText("Data Engineer").closest("li")!.textContent).toContain("Identity provider role dp_engineer");
    expect(within(card).getByText("Inventory Analyst").closest("li")!.textContent).toContain("Identity provider role dp_inventory");
    expect(card.textContent).toContain("Sarah has everything any of these allows.");
    expect(screen.getByText("Primary")).toBeTruthy();
    expect(screen.getByText(/Added by lisa.chang@example.com/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove assigned personas" })).toBeNull();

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

  it("removes a person's assigned personas after naming what goes and what stays (#3561)", () => {
    h.person = byEmail("david.park@example.com");
    render(<PersonPage email="david.park@example.com" onBack={vi.fn()} />);
    const card = screen.getByTestId("personas-card");
    expect(within(card).getByText("Store Manager").closest("li")!.textContent).toContain("Assigned by lisa.chang@example.com, Jan 22");
    fireEvent.click(screen.getByRole("button", { name: "Remove assigned personas" }));
    expect(screen.getByText("Remove David Park's assigned personas?")).toBeTruthy();
    expect(screen.getByText("Store Manager is removed. David keeps Inventory Analyst, from the identity provider.")).toBeTruthy();
    fireEvent.click(lastOf(screen.getAllByRole("button", { name: "Remove assigned personas" })));
    expect(h.ret).toHaveBeenCalledWith("david.park@example.com", expect.anything());
  });

  it("shows assigned personas as not applied while the address is not verified (#3561)", () => {
    h.person = byEmail("amanda.lee@example.com");
    render(<PersonPage email="amanda.lee@example.com" onBack={vi.fn()} />);
    const card = screen.getByTestId("personas-card");
    expect(within(card).getAllByText("Not applied")).toHaveLength(2);
    expect(within(card).getByText("Data Engineer").closest("li")!.textContent).not.toContain("Not applied");
    expect(screen.getByTestId("assigned-not-applied").textContent).toContain(
      "At the last sign-in the identity provider did not say that amanda.lee@example.com is verified. Amanda keeps what the identity provider grants.",
    );
  });

  it("says why else an assigned persona does not apply", () => {
    const david = structuredClone(byEmail("david.park@example.com"));
    h.person = { ...david, personas: [{ name: "partner", display_name: "Partner", external: true }] };
    render(<PersonPage email={david.email} onBack={vi.fn()} />);
    expect(screen.getByTestId("assigned-not-applied").textContent).toContain("Partner is an external persona, and a person who holds one holds it alone.");
    cleanup();
    h.person = { ...david, personas: david.identity_provider_personas };
    render(<PersonPage email={david.email} onBack={vi.fn()} />);
    expect(screen.getByTestId("assigned-not-applied").textContent).toContain("Store Manager is no longer a persona on this platform.");
  });

  it("says why a person holds no persona", () => {
    const kevin = byEmail("kevin.wilson@example.com");
    h.person = kevin;
    render(<PersonPage email={kevin.email} onBack={vi.fn()} />);
    expect(screen.getByText("Their identity provider roles at the last sign-in (contractor) grant no persona.")).toBeTruthy();
    cleanup();
    h.person = { ...kevin, identity_provider_roles: [], signed_in: false };
    render(<PersonPage email={kevin.email} onBack={vi.fn()} />);
    expect(screen.getByText("Their identity provider roles are read at their first sign-in.")).toBeTruthy();
  });

  it("assigns beside what the identity provider grants, and keeps external personas out", () => {
    h.person = byEmail("sarah.chen@example.com");
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Manage personas" }));
    expect(screen.getByText("Assigned personas are added to what the identity provider grants")).toBeTruthy();
    expect(screen.queryByText(/stop applying/)).toBeNull();
    expect(screen.getByTestId("from-identity-provider").textContent).toContain("Data Engineer");
    expect(screen.getByText("Sarah already has it from the identity provider.")).toBeTruthy();
    expect((screen.getByRole("checkbox", { name: /Data Engineer/ }) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("External personas come only from identity provider roles.")).toBeTruthy();
    expect((screen.getByRole("checkbox", { name: /Partner/ }) as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("checkbox", { name: /Administrator/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(h.assign).toHaveBeenCalledWith(
      { email: "sarah.chen@example.com", personas: ["admin"] },
      expect.anything(),
    );
  });

  it("shows the last-administrator refusal and holds Save until the choice changes", () => {
    h.person = byEmail("lisa.chang@example.com");
    h.assignError = new PeopleRefusal(409, "last_administrator", "this is the only person who can reach Administrator; give Administrator to someone else first");
    h.assign.mockImplementation((_v, opts: { onError: () => void }) => opts.onError());
    render(<PersonPage email="lisa.chang@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Manage personas" }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Data Engineer/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Can't remove the administrator persona")).toBeTruthy();
    expect(screen.getByText(/This is the only person who can reach Administrator/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows what moves to the person before the address is added (#2894)", async () => {
    h.person = byEmail("sarah.chen@example.com");
    h.check = (address) => ({ address, moves: { shares: 3, view_shares: 1, site_grants: 0, addresses: 0, directory_entry: true } });
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Add address" }));
    expect(screen.getByText("This address signs in as Sarah")).toBeTruthy();
    const add = () => lastOf(screen.getAllByRole("button", { name: "Add address" })) as HTMLButtonElement;
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "sarah@shared.example.com" } });
    expect(screen.getByTestId("address-checking")).toBeTruthy();
    expect(add().disabled).toBe(true);
    const moves = await screen.findByTestId("address-moves");
    expect(moves.textContent).toContain("Moves to Sarah when added");
    expect(moves.textContent).toContain("3 items shared to this address");
    expect(moves.textContent).toContain("1 saved view shared to this address");
    expect(moves.textContent).toContain("Its assigned personas are not carried over; Sarah keeps their own.");
    expect(add().disabled).toBe(false);
    fireEvent.click(add());
    expect(h.addAddress).toHaveBeenCalledWith({ email: "sarah.chen@example.com", address: "sarah@shared.example.com" }, expect.anything());
  });

  it("says nothing was shared to a new address", async () => {
    h.person = byEmail("sarah.chen@example.com");
    h.check = (address) => ({ address, moves: { shares: 0, view_shares: 0, site_grants: 0, addresses: 0, directory_entry: false } });
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Add address" }));
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "s.chen@example.com" } });
    expect((await screen.findByTestId("address-moves")).textContent).toBe("Nothing has been shared to this address yet.");
  });

  it("refuses an address someone signed in with, or another person's, before Add", async () => {
    h.person = byEmail("sarah.chen@example.com");
    h.check = (address) =>
      address.startsWith("kim.ito")
        ? { address, moves: {}, refused: { code: "address_held", detail: "held", alias: { signed_in: false, held_by: "kim@example.com" } } }
        : { address, moves: {}, refused: { code: "address_signed_in", detail: "signed in", alias: { signed_in: true, last_seen_at: "2026-11-30T12:00:00Z" } } };
    render(<PersonPage email="sarah.chen@example.com" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Add address" }));
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "kim@example.com" } });
    const signedIn = await screen.findByTestId("address-refused");
    expect(signedIn.textContent).toContain("Someone signed in with it on Nov 30, 2026, so it is a person of its own.");
    expect(screen.getByRole("link", { name: "kim@example.com" }).getAttribute("href")).toBe("/portal/admin/users/kim%40example.com");
    expect((lastOf(screen.getAllByRole("button", { name: "Add address" })) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "kim.ito@example.com" } });
    await waitFor(() => expect(screen.getByTestId("address-refused").textContent).toContain("It already signs in as kim@example.com. Remove it from them first."));
    expect(screen.queryByText("This address signs in as Sarah")).toBeNull();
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

  it("say what removing the assigned personas leaves", () => {
    expect(removeAssignedText(byEmail("marcus.johnson@example.com"))).toBe(
      "Inventory Analyst and Finance Executive are removed. The identity provider grants Marcus no persona, so Marcus will have no access until their roles change.",
    );
    expect(nameList(["A", "B", "C"])).toBe("A, B and C");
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
