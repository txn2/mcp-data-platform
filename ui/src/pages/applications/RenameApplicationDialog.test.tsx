import { describe, it, expect, vi, afterEach } from "vitest";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithQuery, serveApplications, signIn } from "@/test/applicationHarness";
import { ApplicationDetailPage } from "./ApplicationDetailPage";

// Renaming an application (#2875): Rename on its page for the owner and
// administrators alone, the platform's account of what moves with the name
// before anything changes, a taken or malformed name refused, and the rename
// sent as rename_to.

afterEach(() => vi.unstubAllGlobals());

function renderPage(app = "app-shop") {
  const onNavigate = vi.fn();
  renderWithQuery(<ApplicationDetailPage app={app} onNavigate={onNavigate} onBack={vi.fn()} />);
  return onNavigate;
}

describe("Rename application", () => {
  it("is offered to the owner and administrators only", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByRole("heading", { name: "shop" });
    expect(screen.queryByRole("button", { name: "Rename" })).toBeNull();
  });

  it("shows the addresses and what changes, then renames", async () => {
    const sent = serveApplications();
    signIn("sarah.chen@example.com", false);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Rename" }));
    expect(screen.getByText(/It keeps its id, parts, releases/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "storefront" } });

    const effects = await screen.findByTestId("application-rename-effects");
    expect(effects).toHaveTextContent("Now shop.pages.example.net");
    expect(effects).toHaveTextContent("After storefront.pages.example.net");
    expect(effects).toHaveTextContent("The old address stops working at once.");
    expect(effects).toHaveTextContent("A bundle exported before the rename imports as a new application named shop.");
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));

    await waitFor(() => expect(sent.some((r) => r.method === "PATCH")).toBe(true));
    const patch = sent.find((r) => r.method === "PATCH");
    expect(patch).toEqual({ method: "PATCH", path: "/api/v1/portal/applications/app-shop", body: { rename_to: "storefront" } });
    expect(await screen.findByRole("heading", { name: "storefront" })).toBeInTheDocument();
  });

  it("refuses a name another application holds, and a malformed one as it is typed", async () => {
    serveApplications();
    signIn("admin@example.com", true);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Rename" }));

    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "shop--v2" } });
    expect(screen.getByText('"--" is kept for site environment addresses; use single hyphens.')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "intake" } });
    expect(await screen.findByText(/an application named intake exists/)).toBeInTheDocument();
    const buttons = screen.getAllByRole("button", { name: "Rename" });
    expect(buttons[buttons.length - 1]).toBeDisabled();
  });
});
