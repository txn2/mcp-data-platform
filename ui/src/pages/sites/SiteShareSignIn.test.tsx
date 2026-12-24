import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { serveSites } from "./siteTestServer";

// #3139: a share to an address no one has signed in at is saved, and the
// Share dialog and the Access tab say so, so a misspelt address is seen.

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

async function shareWith(address: string) {
  renderWithQuery(<SiteDetailPage site="marketing" tab="environments" onNavigate={vi.fn()} />);
  const stage = await screen.findByTestId("env-stage");
  fireEvent.click(within(stage).getByRole("button", { name: "Share" }));
  const dialog = await screen.findByRole("dialog", { name: "Share marketing" });
  const box = within(dialog).getByRole("combobox", { name: "Name, email or persona" });
  fireEvent.change(box, { target: { value: address } });
  await waitFor(() => expect(within(dialog).getByRole("option", { name: new RegExp(`^Add ${address.replace(/\./g, "\\.")}`) })).toBeInTheDocument());
  fireEvent.keyDown(box, { key: "Enter" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Share" }));
}

describe("sharing with an address no one has signed in at (#3139)", () => {
  it("saves the grant and says it takes effect at the first sign-in", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    await shareWith("jo@example.org");
    const note = await screen.findByTestId("share-not-signed-in");
    expect(note).toHaveTextContent("jo@example.org has not signed in to the platform yet. The grant is saved, and takes effect the first time that address signs in.");
    expect(sent.some((r) => r.method === "PUT" && r.path === "/api/v1/portal/sites/marketing/access")).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("closes with no note for an address someone uses", async () => {
    serveSites();
    signIn("admin@example.com", true);
    await shareWith("lee@example.com");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.queryByTestId("share-not-signed-in")).toBeNull();
  });

  it("marks the address on the Access tab", async () => {
    serveSites();
    signIn("admin@example.com", true);
    await fetch("/api/v1/portal/sites/marketing/access", { method: "PUT", body: JSON.stringify({ email: "jo@example.org", level: "view", environments: ["stage"] }) });
    renderWithQuery(<SiteDetailPage site="marketing" tab="access" onNavigate={vi.fn()} />);
    const row = (await screen.findByText("jo@example.org")).closest("tr")!;
    expect(within(row).getByText("Not signed in yet")).toBeInTheDocument();
    const known = screen.getByText("david.park@example.com").closest("tr")!;
    expect(within(known).queryByText("Not signed in yet")).toBeNull();
  });
});
