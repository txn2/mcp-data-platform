import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ChangelogPage } from "./ChangelogPage";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the Change Log (#3553)", () => {
  it("says what it records and what it does not, with or without entries", async () => {
    signIn("admin@example.com", true);
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ data: [], total: 0 }), { headers: { "Content-Type": "application/json" } })));
    renderWithQuery(<ChangelogPage />);
    expect(await screen.findByText("No changes recorded yet")).toBeInTheDocument();
    expect(screen.getByText(/the platform's description, the agent instructions, the list of hidden tools or a tool's description/)).toBeInTheDocument();
    expect(screen.getByText(/Changes to Settings, connections and personas are not recorded here\./)).toBeInTheDocument();
    expect(screen.queryByText(/all configuration changes/)).toBeNull();
  });
});
