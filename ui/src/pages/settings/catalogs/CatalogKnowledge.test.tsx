import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import { serveVendorKnowledge } from "@/test/vendorKnowledgeHarness";
import { CatalogKnowledge } from "./CatalogKnowledge";

afterEach(() => vi.unstubAllGlobals());

describe("CatalogKnowledge", () => {
  it("shows the masked URL, trust, pages, automations, the held update and history", async () => {
    serveVendorKnowledge();
    renderWithQuery(<CatalogKnowledge catalogID="stripe-api-2025-01" isReadOnly={false} />);
    expect(await screen.findByPlaceholderText(/key=••••••/)).toBeInTheDocument();
    expect(screen.getByText("acme-billing-test")).toBeInTheDocument();
    expect(screen.getByText("not counted")).toBeInTheDocument();
    expect(screen.getByText("Entry page")).toBeInTheDocument();
    expect(screen.getByText(/Names a tool this platform doesn't have/)).toBeInTheDocument();
    expect(screen.getAllByText("lib:stripe-api-2025-01/pagination")).toHaveLength(2);
    expect(screen.getByText("2 automations load version 2")).toBeInTheDocument();
    expect(screen.getByText(/Tests cover 64%/)).toBeInTheDocument();
    const update = screen.getByRole("region", { name: "Update waiting for review" });
    expect(within(update).getByText("Version 4 from version 3")).toBeInTheDocument();
    expect(within(update).getByText(/Removed: leaves search and fetch/)).toBeInTheDocument();
    expect(within(update).getByText("+ - 200 read requests per second.")).toBeInTheDocument();
    expect(screen.getByText(/First import: 3 pages, 2 automations/)).toBeInTheDocument();
    expect(screen.getByText("admin@acme.example.com, Check now")).toBeInTheDocument();
  });

  it("restores a hidden page, accepts the update and saves the settings", async () => {
    const sent = serveVendorKnowledge();
    renderWithQuery(<CatalogKnowledge catalogID="stripe-api-2025-01" isReadOnly={false} />);
    fireEvent.click(await screen.findByRole("button", { name: "Restore" }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/pages/webhooks/restore"))).toBe(true));
    fireEvent.click(screen.getByRole("button", { name: "Accept" }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/knowledge/accept"))).toBe(true));
    fireEvent.change(screen.getByLabelText("Knowledge URL"), { target: { value: "https://docs.stripe.example/new.tar.gz" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent.find((r) => r.method === "PUT")?.body).toEqual({
      url: "https://docs.stripe.example/new.tar.gz", hold: true, refresh_interval_seconds: 86400,
    }));
    fireEvent.click(screen.getByRole("button", { name: /Check now/ }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/knowledge/check"))).toBe(true));
  });

  it("says a catalog has no knowledge URL and no trusted connection", async () => {
    serveVendorKnowledge();
    renderWithQuery(<CatalogKnowledge catalogID="github-rest-2025-01" isReadOnly />);
    expect(await screen.findByText(/This catalog has no knowledge URL/)).toBeInTheDocument();
    expect(screen.getByText("No trusted connection")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
  });
});
