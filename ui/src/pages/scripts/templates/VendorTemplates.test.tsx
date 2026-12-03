import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import { serveVendorKnowledge } from "@/test/vendorKnowledgeHarness";
import { VendorTemplates } from "./VendorTemplates";
import { VendorTemplatePage } from "./VendorTemplatePage";
import { VendorLibraryNotices, libraryNotice } from "./VendorLibraryNotices";

afterEach(() => vi.unstubAllGlobals());

describe("vendor templates", () => {
  it("lists a vendor's templates and opens one", async () => {
    serveVendorKnowledge();
    const nav = vi.fn();
    renderWithQuery(<VendorTemplates onNavigate={nav} />);
    expect(await screen.findByText("refund_report")).toBeInTheDocument();
    expect(screen.getByText("Stripe")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Use this" }));
    expect(nav).toHaveBeenCalledWith("/automations/templates/stripe-api-2025-01/refund_report");
  });

  it("flags what reaches outside the catalog and creates the copy", async () => {
    const sent = serveVendorKnowledge();
    const nav = vi.fn();
    renderWithQuery(<VendorTemplatePage catalog="stripe-api-2025-01" name="refund_report" onNavigate={nav} />);
    expect(await screen.findByText("Outside Stripe")).toBeInTheDocument();
    expect(screen.getByText("Reaches outside its catalog")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Bad Name" } });
    expect(screen.getByRole("button", { name: "Create automation" })).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "daily_refunds" } });
    fireEvent.click(screen.getByRole("button", { name: "Create automation" }));
    await waitFor(() => expect(nav).toHaveBeenCalledWith("/automations/script-001"));
    expect(sent.find((r) => r.method === "POST")?.body).toEqual({ name: "daily_refunds", connection: "acme-billing" });
  });

  it("says a template it cannot read was not found", async () => {
    serveVendorKnowledge();
    renderWithQuery(<VendorTemplatePage catalog="other" name="x" onNavigate={vi.fn()} />);
    expect(await screen.findByText(/This template was not found/)).toBeInTheDocument();
  });
});

describe("vendor library notices", () => {
  it("says a newer version is available", async () => {
    serveVendorKnowledge();
    renderWithQuery(<VendorLibraryNotices scriptId="script-001" />);
    expect(await screen.findByText("A newer vendor library")).toBeInTheDocument();
    expect(screen.getByText(/Version 3 is available/)).toBeInTheDocument();
  });

  it("says the vendor is no longer trusted, and nothing when current", () => {
    const untrusted = libraryNotice({ name: "stripe/pagination", vendor: "Stripe", version: 2, latest: 3, trusted: false });
    expect(untrusted?.title).toBe("Vendor no longer trusted");
    expect(untrusted?.body).toContain("keeps running version 2");
    expect(libraryNotice({ name: "stripe/pagination", vendor: "", version: 3, latest: 3, trusted: true })).toBeNull();
  });
});
