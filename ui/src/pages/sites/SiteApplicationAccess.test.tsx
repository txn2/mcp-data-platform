import { describe, it, expect, vi, afterEach } from "vitest";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import type { Site, SiteEnvironment } from "@/api/portal/hooks/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { EnvironmentSettingsDialog } from "./SiteEnvironmentDialogs";

// #2878: an environment that is part of an application may be opened to
// everyone the application environment's identity provider signs in; one
// that requires approval waits in Approvals and keeps platform sign-in.

afterEach(() => vi.unstubAllGlobals());

function env(over: Partial<SiteEnvironment>): SiteEnvironment {
  return {
    name: "prod", release: 1, requires_approval: true, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 0,
    keep_releases_default: true, releases_kept: 1, updated_at: "", ...over,
  } as SiteEnvironment;
}

function site(e: SiteEnvironment): Site {
  return { name: "partner-web", environments: [e], permissions: { own: true, manage: true }, main_environment: "", address: "" } as unknown as Site;
}

function answer(body: unknown) {
  const sent: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: string, init?: RequestInit) => {
      sent.push(typeof init?.body === "string" ? JSON.parse(init.body) : undefined);
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
  return sent;
}

describe("who can open an environment (#2878)", () => {
  it("offers the application's people once the environment is part of an application, and says it waits for approval", async () => {
    signIn("asset.owner@example.com", false);
    const e = env({ application: { id: "app_1", name: "partner" } });
    const sent = answer({ site: site(e), status: "awaiting_approval", approval: { id: "apr_9" } });
    const onClose = vi.fn();
    renderWithQuery(<EnvironmentSettingsDialog site={site(e)} env={e} onClose={onClose} />);
    expect(screen.getByRole("radio", { name: /People with platform access/ })).toBeChecked();
    fireEvent.click(screen.getByRole("radio", { name: /People the application signs in/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent[0]).toMatchObject({ access: "application" }));
    expect(await screen.findByText("Waiting for approval")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the request" })).toHaveAttribute("href", "/portal/approvals/apr_9");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("does not offer it to an environment that is part of no application", () => {
    signIn("asset.owner@example.com", false);
    const e = env({});
    renderWithQuery(<EnvironmentSettingsDialog site={site(e)} env={e} onClose={() => {}} />);
    expect(screen.getByRole("radio", { name: /People the application signs in/ })).toBeDisabled();
    expect(screen.getByText(/Available once prod is part of an application/)).toBeInTheDocument();
  });

  it("sends no access when it is unchanged", async () => {
    signIn("asset.owner@example.com", false);
    const e = env({ application: { id: "app_1", name: "partner" }, access: "application", requires_approval: false });
    const sent = answer({ site: site(e), status: "done" });
    renderWithQuery(<EnvironmentSettingsDialog site={site(e)} env={e} onClose={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent.length).toBe(1));
    expect(sent[0]).not.toHaveProperty("access");
  });
});
