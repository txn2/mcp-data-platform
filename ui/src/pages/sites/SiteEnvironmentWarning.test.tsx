import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { SiteEnvironment } from "@/api/portal/hooks/sites";
import { SiteDetailPage } from "./SiteDetailPage";
import { MissingEnvironment } from "./SiteEnvironments";

// #3023: a site environment whose application has no environment of its name
// answers Not found from its endpoints. Its card says so, naming the
// application and the way out; once the application has the environment the
// server sets no warning and the card shows none, and a site that is no
// application's part never shows one.

afterEach(() => {
  vi.unstubAllGlobals();
});

beforeEach(() => {
  resetSitesMock();
});

const WARNING = "application reports has no environment named stage, so this environment's /endpoints/ answer 404 until reports has one: add it to the application, or remove stage from the site";

// serve answers from the mock handlers, adding a stage environment to
// annual-report (a part of the application reports, which has dev and prod)
// that carries the server's warning when warn is set.
function serve(warn: boolean) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const res = await getResponse(handlers, new Request(url, init));
      if (!res) return new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
      if ((init?.method ?? "GET") !== "GET" || url.pathname !== "/api/v1/portal/sites/annual-report") return res;
      const site = (await res.json()) as { environments: SiteEnvironment[] };
      const prod = site.environments[site.environments.length - 1]!;
      const stage: SiteEnvironment = { ...prod, name: "stage", release: 1, ...(warn ? { warning: WARNING } : {}) };
      site.environments = [...site.environments.slice(0, -1), stage, prod];
      return new Response(JSON.stringify(site), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
}

describe("An environment its application lacks (#3023)", () => {
  it("warns on that environment's card, naming the application and linking to it", async () => {
    serve(true);
    signIn("admin@example.com", true);
    const onNavigate = vi.fn();
    renderWithQuery(<SiteDetailPage site="annual-report" tab="environments" onNavigate={onNavigate} />);

    const warning = await screen.findByTestId("env-warning-stage");
    expect(warning).toHaveTextContent("The application reports has no environment named stage, so this environment's endpoints answer Not found. Add stage to reports, or remove this environment.");
    fireEvent.click(within(warning).getByRole("link", { name: "reports" }));
    expect(onNavigate).toHaveBeenCalledWith("/applications/reports");
    expect(screen.queryByTestId("env-warning-dev")).toBeNull();
    expect(screen.queryByTestId("env-warning-prod")).toBeNull();
  });

  it("shows no warning once the application has the environment", async () => {
    serve(false);
    signIn("admin@example.com", true);
    renderWithQuery(<SiteDetailPage site="annual-report" tab="environments" onNavigate={vi.fn()} />);

    await screen.findByTestId("env-stage");
    expect(screen.queryByTestId(/^env-warning-/)).toBeNull();
  });

  it("never shows one on a site that is no application's part", async () => {
    serve(true);
    signIn("admin@example.com", true);
    renderWithQuery(<SiteDetailPage site="marketing" tab="environments" onNavigate={vi.fn()} />);

    await screen.findByTestId("env-stage");
    expect(screen.queryByTestId(/^env-warning-/)).toBeNull();
  });

  it("reads the server's sentence to someone who may not open the application", () => {
    const env = { name: "stage", warning: WARNING } as SiteEnvironment;
    render(<MissingEnvironment env={env} onNavigate={vi.fn()} />);
    expect(screen.getByTestId("env-warning-stage")).toHaveTextContent(WARNING);
    expect(screen.queryByRole("link")).toBeNull();
  });
});
