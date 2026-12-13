import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, within } from "@testing-library/react";
import type { ApplicationSummary } from "@/api/portal/hooks/applications";
import { renderWithQuery, serveApplications, signIn } from "@/test/applicationHarness";
import { ApplicationsPage } from "./ApplicationsPage";
import { needsAttention, statusNotes } from "./ApplicationStatus";

// #2950: the Applications list says how each one stands and narrows to the ones
// that need someone.

beforeEach(() => window.history.replaceState(null, "", "/portal/applications"));
afterEach(() => vi.unstubAllGlobals());

const app = (counts?: Partial<NonNullable<ApplicationSummary["counts"]>>) =>
  ({ counts: counts && { known: true, problems: 0, blocking: 0, unreleased: 0, migrations: [], ...counts } }) as ApplicationSummary;

describe("an application's status", () => {
  it("names what it needs, the worst first", () => {
    const notes = statusNotes(app({ problems: 1, blocking: 2, unreleased: 1, migrations: [{ environment: "dev", pending: 0 }, { environment: "prod", pending: 1 }] }));
    expect(notes.map((n) => n.text)).toEqual(["1 problem", "2 stop a release", "1 unreleased part", "1 migration pending in prod"]);
    expect(statusNotes(app({ migrations: [{ environment: "", pending: 2 }] }))[0]!.text).toBe("2 migrations pending");
  });

  it("needs attention with something to do, or when it could not be read", () => {
    expect([app(), app({}), app({ known: false }), app({ unreleased: 1 })].map(needsAttention)).toEqual([false, false, true, true]);
  });

  it("is in the list, which narrows to the applications that need attention", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderWithQuery(<ApplicationsPage onNavigate={vi.fn()} />);
    expect(await screen.findByTestId("application-row-app-shop")).toHaveTextContent("2 problems1 stops a release3 unreleased parts2 migrations pending in dev");
    expect(screen.getByTestId("application-row-app-intake")).toHaveTextContent("Nothing to do");
    const show = screen.getByRole("group", { name: "Show" });
    fireEvent.click(within(show).getByRole("button", { name: /^Needs attention 2/ }));
    expect(screen.queryByTestId("application-row-app-intake")).toBeNull();
    expect(screen.getByText("2 applications need attention")).toBeInTheDocument();
    expect(window.location.search).toBe("?show=attention");
    fireEvent.click(within(show).getByRole("button", { name: /^All 3/ }));
    expect(screen.getByTestId("application-row-app-intake")).toBeInTheDocument();
    expect(window.location.search).toBe("");
  });
});
