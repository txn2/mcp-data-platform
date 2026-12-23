import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Site, SiteGrant } from "@/api/portal/hooks/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteAccessTab } from "./SiteAccess";
import { grantWords, internalWords } from "./SiteRemovals";

const grant = (over: Partial<SiteGrant>) =>
  ({ email: "", persona: "", level: "view", environments: [], granted_by: "dan@example.com", created_at: "2026-12-10T00:00:00Z", ...over }) as SiteGrant;

const site = {
  name: "autumn-fair",
  environments: [{ name: "dev", internal_view: false }, { name: "staging", internal_view: false }, { name: "prod", internal_view: true }],
  domains: [],
  created_at: "2026-11-12T00:00:00Z",
  permissions: { own: true, manage: true },
} as unknown as Site;

let refuse = false;
const writes: { method: string; url: string; body: string }[] = [];

beforeEach(() => {
  refuse = false;
  writes.length = 0;
  signIn("dan@example.com", false);
  vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
    const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });
    if (init?.method && init.method !== "GET") {
      writes.push({ method: init.method, url: input, body: String(init.body ?? "") });
      return refuse ? json({ detail: "the site is being removed" }, 409) : json({});
    }
    if (input.endsWith("/team-grants")) return json({ grants: [], projects: [] });
    if (input.endsWith("/access")) {
      return json({
        owner_email: "dan@example.com",
        personas: [],
        grants: [grant({ email: "priya@example.com", level: "manage" }), grant({ email: "sam@example.com", environments: ["dev", "staging"] }), grant({ persona: "analyst", environments: ["prod"] })],
      });
    }
    return json({ users: [], total: 0 });
  }));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const removeIn = async (text: string) => {
  const row = (await screen.findByText(text)).closest("tr")!;
  fireEvent.click(within(row).getByRole("button", { name: "Remove" }));
};

describe("removing access to a site (#3550)", () => {
  it.each([
    ["priya@example.com", "Remove priya@example.com from autumn-fair?", "They can no longer manage the site or open its private environments."],
    ["sam@example.com", "Remove sam@example.com from autumn-fair?", "They can no longer open dev and staging."],
    ["analyst", "Remove the analyst persona from autumn-fair?", "Everyone who reaches prod only through this persona can no longer open it."],
    ["Everyone internal", "Stop sharing prod with everyone internal?", "Only the people, personas and teams listed can open prod."],
  ])("asks before %s is removed, and Cancel changes nothing", async (row, title, said) => {
    renderWithQuery(<SiteAccessTab site={site} />);
    await removeIn(row);
    const dialog = screen.getByRole("dialog", { name: title });
    expect(dialog).toHaveTextContent(said);
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(writes).toHaveLength(0);

    await removeIn(row);
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(writes).toHaveLength(1);
  });

  it("keeps the question open with the server's reason when it refuses", async () => {
    refuse = true;
    renderWithQuery(<SiteAccessTab site={site} />);
    await removeIn("sam@example.com");
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    expect(await within(screen.getByRole("dialog")).findByText(/the site is being removed/)).toBeInTheDocument();
  });

  it("says a person may still get in only while something else is listed", () => {
    expect(grantWords(grant({ email: "sam@example.com" }), "autumn-fair", false).description).toBe("They can no longer open any private environment.");
    expect(grantWords(grant({ email: "sam@example.com" }), "autumn-fair", true).description).toContain("A persona or team they belong to can still let them in.");
    expect(internalWords(["dev", "staging", "prod"]).title).toBe("Stop sharing dev, staging and prod with everyone internal?");
  });
});
