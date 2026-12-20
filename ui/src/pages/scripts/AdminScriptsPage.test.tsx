import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, fireEvent, cleanup, within } from "@testing-library/react";
import { renderWithQuery as render } from "@/test/applicationHarness";
import { AdminScriptsPage } from "./AdminScriptsPage";

// The administrator's section is the owners' two listings, told who is reading
// (#1407). Each listing has its own tests; what this file covers is that this
// page reads them as an administrator and links into its own section.
// The project tags and filter (#2990) read the caller's projects; none here.
vi.mock("@/api/portal/hooks/projects", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/portal/hooks/projects")>()),
  useProjects: () => ({ data: { projects: [] } }),
  useItemProjects: () => ({ data: { projects: [] } }),
  useItemsProjects: () => ({ data: {} }),
  useProjectCounts: () => ({ data: undefined }),
  useProjectKindItems: () => ({ data: [] }),
  useProjectKnowledge: () => ({ data: { pages: [] } }),
  useLinkToProject: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useUnlinkItem: () => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock("@/api/portal/hooks/scripts", () => ({
  useScriptListing: vi.fn(),
  useScriptRunListing: vi.fn(),
}));

// The Runs tab also reads the Prometheus proxy. It only has to answer here;
// the aggregation math has its own tests in runMetrics.test.ts.
vi.mock("@/api/observability/hooks", () => ({
  isBackendUnconfigured: vi.fn(() => true),
  useObservabilityQuery: vi.fn(() => ({ data: undefined, error: null, isLoading: false })),
  useObservabilityQueryRange: vi.fn(() => ({ data: undefined, error: null, isLoading: false })),
}));

// The Schedules tab reads the fire layout (#1891); an account with nothing
// scheduled is what these page tests need from it.
vi.mock("@/api/portal/hooks/scheduleTimeline", async (importActual) => ({
  ...(await importActual<object>()),
  useScheduleTimeline: vi.fn(() => ({
    data: { timezone: "UTC", unreadable: [], sections: [] },
    isLoading: false,
    error: null,
  })),
}));

// The Handlers tab (#2435) reads every handler; HandlersTab.test.tsx covers
// its filters, so here it only has to answer.
vi.mock("@/api/admin/hooks/handlers", () => ({
  useAdminHandlers: vi.fn(() => ({
    data: {
      data: [
        {
          id: "sched-001",
          kind: "schedule",
          type: "schedule",
          script_id: "script-001",
          script_name: "daily-sales-report",
          owner_email: "sarah.chen@example.com",
          target: "0 7 * * 1-5 America/Los_Angeles",
          enabled: true,
          created_by: "sarah.chen@example.com",
          created_at: "2026-10-16T15:20:00Z",
        },
      ],
      total: 1,
    },
    isLoading: false,
    isError: false,
  })),
}));

import { useScriptListing, useScriptRunListing } from "@/api/portal/hooks/scripts";

const mockScripts = vi.mocked(useScriptListing);
const mockRuns = vi.mocked(useScriptRunListing);
const onNavigate = vi.fn();

function query<T>(data: T) {
  return { data, isLoading: false, error: null } as never;
}

const script = {
  script: {
    id: "script-001",
    name: "daily-sales-report",
    display_name: "Daily Sales Report",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 2,
    updated_at: new Date().toISOString(),
  },
  owned: true,
};

const run = {
  id: "run-042",
  script_id: "script-001",
  script_name: "Daily Sales Report",
  status: "succeeded",
  trigger: "schedule",
  version: 2,
  fire_time: new Date("2026-08-14T07:00:00Z").toISOString(),
  finished_at: new Date("2026-08-14T07:00:08Z").toISOString(),
  duration_ms: 8_420,
  output_count: 1,
};

beforeEach(() => {
  vi.clearAllMocks();
  mockScripts.mockReturnValue(query({ data: [script], total: 1 }));
  mockRuns.mockReturnValue(query({ data: [run], total: 1, limit: 50 }));
});

afterEach(cleanup);

describe("AdminScriptsPage", () => {
  // #1891: a third tab, between the two that were there, and the page still
  // opens on the listing. #1965 removed the fourth; #2208 added Endpoints and
  // #2435 Handlers.
  it("reads Automations, Schedules, Runs, Endpoints, Handlers, and opens on Automations", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    // The page's own strip is the first; the listing has a scope switch below it.
    const strip = screen.getAllByRole("tablist")[0]!;
    expect(within(strip).getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Automations",
      "Schedules",
      "Runs",
      "Endpoints",
      "Handlers",
    ]);
    expect(screen.getByRole("tab", { name: "Automations" })).toHaveAttribute("aria-selected", "true");
  });

  // Handlers has an address of its own (#2435), so a bookmark and a back link
  // land on it, and leaving it goes back to the section's address.
  it("moves to Handlers' own address, and back to the section's on leaving it", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Handlers" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/admin/automations/handlers");
    expect(screen.getByRole("tab", { name: "Handlers" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("admin-handler-row")).toHaveTextContent("daily-sales-report");

    fireEvent.mouseDown(screen.getByRole("tab", { name: "Runs" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/admin/automations");
  });

  it("opens on Handlers when the address names it", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} tab="handlers" />);
    expect(screen.getByRole("tab", { name: "Handlers" })).toHaveAttribute("aria-selected", "true");
    fireEvent.click(screen.getByTestId("admin-handler-row"));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-001");
  });

  it("sends a reader with nothing scheduled from Schedules back to Automations", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Schedules" }));
    fireEvent.click(screen.getByRole("button", { name: "Go to Automations" }));
    expect(screen.getByRole("tab", { name: "Automations" })).toHaveAttribute("aria-selected", "true");
  });
  it("lists every script with whose it is", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    // The column is Author on both surfaces now, and sorts (#1795).
    expect(screen.getByRole("columnheader", { name: /Author/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /Daily Sales Report/ })).toHaveTextContent(
      "sarah.chen",
    );
  });

  it("opens the script itself, on the same page its owner opens", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    fireEvent.click(screen.getByRole("row", { name: /Daily Sales Report/ }));

    // The listing lists; the detail page is where an administrator runs, edits
    // and schedules. A second surface here would have been a second answer to
    // what an administrator can do with a script.
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-001");
  });

  it("switches to what the platform has been running", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Runs" }));

    // The metrics backend is unconfigured in this test, so the tab says so and
    // still stands the run history up from the platform's own records.
    expect(screen.getByText(/Every run the platform executed/)).toBeInTheDocument();
    expect(screen.getByText(/no metrics backend configured/)).toBeInTheDocument();
    expect(screen.getByText("Recent runs")).toBeInTheDocument();
  });

  // A run in the operator's listing opens where the reader is, not in the
  // owner's section (#1407).
  it("opens a run under the administrator's own section", () => {
    render(<AdminScriptsPage onNavigate={onNavigate} />);
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Runs" }));
    fireEvent.click(screen.getByRole("row", { name: /Daily Sales Report/ }));

    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-001/runs/run-042");
  });
});
