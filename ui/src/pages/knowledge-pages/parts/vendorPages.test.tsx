import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import type { KnowledgePage } from "@/api/portal/types";
import { BuiltinBadge } from "@/components/knowledge/BuiltinBadge";
import { pageSubtitle } from "./KnowledgePageDetail";
import { vendorNames } from "./listSections";

const page = (over: Partial<KnowledgePage>): KnowledgePage => ({
  id: "p", title: "T", body: "", tags: [], current_version: 3,
  created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-02T10:00:00Z", ...over,
});

describe("vendor pages (#2880)", () => {
  it("says whose a vendor page is", () => {
    expect(pageSubtitle(page({ vendor_catalog: "stripe", vendor: "Stripe" }))).toMatch(/^From Stripe · read-only · Version 3 · updated /);
    expect(pageSubtitle(page({ updated_by: "ana@example.com" }))).toBe("v3 · last edited by ana@example.com");
  });

  it("names each vendor in a list once", () => {
    expect(vendorNames([page({ vendor_catalog: "stripe", vendor: "Stripe" }), page({ vendor_catalog: "stripe", vendor: "Stripe" }), page({}), page({ vendor_catalog: "gh" })]))
      .toEqual(["Stripe", "gh"]);
  });

  it("marks a vendor page with the vendor", () => {
    render(<BuiltinBadge vendor="Stripe" />);
    expect(screen.getByText("Stripe")).toBeInTheDocument();
  });
});
