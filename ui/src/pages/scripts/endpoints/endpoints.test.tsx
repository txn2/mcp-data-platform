import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { renderWithQuery as render } from "@/test/applicationHarness";
import { mockAdminEndpoints, mockEndpointDetail } from "@/mocks/data/endpoints";

// The admin Endpoints page (#2208): every binding with its automation and
// owner, a public one marked apart, filters, a row opening the endpoint, and
// the endpoint's page with its figures, refusals, failures and on/off.

const h = vi.hoisted(() => ({
  list: { data: undefined as unknown, isLoading: false, isError: false },
  detail: { data: undefined as unknown, isLoading: false, isError: false },
  params: [] as Record<string, unknown>[],
  setEnabled: vi.fn(),
  enabledFor: [] as string[],
}));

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

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  return {
    ...actual,
    useAdminEndpoints: (params: Record<string, unknown>) => {
      h.params.push(params);
      return h.list;
    },
    useAdminEndpoint: () => h.detail,
  };
});

vi.mock("@/api/portal/hooks/scriptEndpoint", () => ({
  useSetScriptEndpointEnabled: (handler: string) => {
    h.enabledFor.push(handler);
    return { mutate: h.setEnabled, isPending: false };
  },
}));

vi.mock("@/api/portal/hooks/scriptListFilter", () => ({
  useScriptListing: () => ({
    isLoading: false,
    data: { data: [{ script: { id: "script-001", name: "daily-sales-report", display_name: "Daily Sales Report", owner_email: "sarah.chen@example.com" } }] },
  }),
}));

vi.mock("@tanstack/react-query", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@tanstack/react-query")>();
  return { ...actual, useQueryClient: () => ({ invalidateQueries: vi.fn() }) };
});

import { EndpointsTab } from "./EndpointsTab";
import { EndpointDetailPage } from "./EndpointDetailPage";
import { AdminScriptRoutes } from "../AdminScriptRoutes";

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
  h.params.length = 0;
  h.list = {
    data: { range: "day", since: "", endpoints: mockAdminEndpoints, total: mockAdminEndpoints.length, page: 1, per_page: 50 },
    isLoading: false,
    isError: false,
  };
  h.detail = { data: mockEndpointDetail("contact", "day"), isLoading: false, isError: false };
});

describe("EndpointsTab", () => {
  it("lists every binding with its automation, owner and access mode, marking a public one", () => {
    render(<EndpointsTab onNavigate={vi.fn()} />);
    const rows = screen.getAllByRole("row").slice(1);
    expect(rows).toHaveLength(3);
    const contact = within(rows[0]!);
    expect(contact.getByText("contact")).toBeInTheDocument();
    expect(contact.getByText("Contact Form")).toBeInTheDocument();
    expect(contact.getByText("marcus.webb@example.com")).toBeInTheDocument();
    const check = contact.getByText("Bot check: default");
    expect(check).toHaveAttribute("data-access", "bot_check");
    expect(check).toHaveAttribute("title", "Provider: Proof of work");
    expect(contact.getByText("1,873")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("Authenticated (API key or session)")).toHaveAttribute("data-access", "authenticated");
    const open = within(rows[2]!).getByText("Public");
    expect(open).toHaveAttribute("data-access", "public");
    expect(open).toHaveAttribute("title", "Answers anyone, with no check.");
  });

  it("opens an endpoint on row click", () => {
    const onNavigate = vi.fn();
    render(<EndpointsTab onNavigate={onNavigate} />);
    fireEvent.click(screen.getByText("store-lookup"));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/endpoints/store-lookup");
  });

  it("reads an empty deployment as empty, and a failed read as failed", () => {
    h.list = { data: { range: "day", since: "", endpoints: [], total: 0, page: 1, per_page: 50 }, isLoading: false, isError: false };
    render(<EndpointsTab onNavigate={vi.fn()} />);
    expect(screen.getByText(/No automation answers HTTP requests yet/)).toBeInTheDocument();
    cleanup();
    h.list = { data: undefined, isLoading: false, isError: true };
    render(<EndpointsTab onNavigate={vi.fn()} />);
    expect(screen.getByText("The endpoints could not be read.")).toBeInTheDocument();
  });

  it("pages through more endpoints than a page holds, reading each page from the server (#2251)", () => {
    h.list = {
      data: { range: "day", since: "", endpoints: mockAdminEndpoints, total: 226, page: 1, per_page: 50 },
      isLoading: false,
      isError: false,
    };
    render(<EndpointsTab onNavigate={vi.fn()} />);
    expect(screen.getByText(/of 226/)).toBeInTheDocument();
    expect(h.params[h.params.length - 1]).toMatchObject({ range: "day", access: "", status: "", page: 1, perPage: 50 });
    fireEvent.click(screen.getByRole("button", { name: /next/i }));
    expect(h.params[h.params.length - 1]).toMatchObject({ page: 2 });
  });

  it("filters on the server and starts again at the first page (#2251)", () => {
    h.list = {
      data: { range: "day", since: "", endpoints: mockAdminEndpoints, total: 226, page: 1, per_page: 50 },
      isLoading: false,
      isError: false,
    };
    render(<EndpointsTab onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /next/i }));
    fireEvent.click(screen.getByRole("combobox", { name: "Filter by access" }));
    fireEvent.click(screen.getByRole("option", { name: "Public" }));
    expect(h.params[h.params.length - 1]).toMatchObject({ access: "public", page: 1 });
  });

  it("says a filter matched nothing rather than that nothing is bound", () => {
    render(<EndpointsTab onNavigate={vi.fn()} />);
    h.list = { data: { range: "day", since: "", endpoints: [], total: 0, page: 1, per_page: 50 }, isLoading: false, isError: false };
    fireEvent.click(screen.getByRole("combobox", { name: "Filter by status" }));
    fireEvent.click(screen.getByRole("option", { name: "Off" }));
    expect(screen.getByText("No endpoint matches these filters.")).toBeInTheDocument();
    expect(screen.queryByText(/No automation answers HTTP requests yet/)).toBeNull();
  });

  it("picks an automation to bind on its own page", () => {
    const onNavigate = vi.fn();
    render(<EndpointsTab onNavigate={onNavigate} />);
    fireEvent.click(screen.getByRole("button", { name: "Bind an automation" }));
    fireEvent.click(screen.getByRole("button", { name: /Daily Sales Report/ }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-001");
  });
});

describe("EndpointDetailPage", () => {
  it("shows the figures, refusals by reason and the failed requests", () => {
    render(<EndpointDetailPage name="contact" onNavigate={vi.fn()} />);
    expect(screen.getByRole("heading", { name: "contact" })).toBeInTheDocument();
    expect(screen.getByTestId("endpoint-access")).toHaveTextContent("Requires the bot check default (Proof of work) on every method.");
    expect(screen.getByText("1,840")).toBeInTheDocument();
    expect(screen.getByText("handle(req) failed: the CRM answered 503")).toBeInTheDocument();
    expect(screen.queryByText("Top callers"), "a bot_check endpoint has no authenticated callers").toBeNull();
  });

  it("turns the endpoint off and opens its automation to edit it", () => {
    const onNavigate = vi.fn();
    render(<EndpointDetailPage name="contact" onNavigate={onNavigate} />);
    fireEvent.click(screen.getByRole("button", { name: "Turn off" }));
    expect(h.setEnabled).toHaveBeenCalledWith(false, expect.anything());
    // #3543: it names the endpoint, not the automation the endpoint belongs to.
    expect(new Set(h.enabledFor)).toEqual(new Set(["ep-001"]));
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-002");
    fireEvent.click(screen.getByRole("button", { name: /All endpoints/ }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/endpoints");
  });

  it("names an authenticated endpoint's callers and its busiest ones, and the refusals of a caller it does not admit", () => {
    h.detail = { data: mockEndpointDetail("store-lookup", "week"), isLoading: false, isError: false };
    render(<EndpointDetailPage name="store-lookup" onNavigate={vi.fn()} />);
    expect(screen.getByTestId("endpoint-access")).toHaveTextContent("Admits: Persona analyst, API key store-sync.");
    expect(screen.getByText("Caller not admitted")).toBeInTheDocument();
    expect(screen.getByText("sarah.chen@example.com")).toBeInTheDocument();
    expect(screen.getByText("No failed request in the last 7 days.")).toBeInTheDocument();
  });
});

describe("EndpointDetailPage on a public endpoint", () => {
  it("says it answers anyone with no check", () => {
    h.detail = { data: mockEndpointDetail("store-hours", "day"), isLoading: false, isError: false };
    render(<EndpointDetailPage name="store-hours" onNavigate={vi.fn()} />);
    expect(screen.getByTestId("endpoint-access")).toHaveTextContent("Answers anyone, with no check.");
  });
});

describe("AdminScriptRoutes", () => {
  it("routes the Endpoints tab and an endpoint before an automation's address", () => {
    render(<AdminScriptRoutes route="/admin/automations/endpoints/contact" onNavigate={vi.fn()} />);
    expect(screen.getByRole("heading", { name: "contact" })).toBeInTheDocument();
  });

  it("shows the tab the address names, after Back too", () => {
    const { rerender } = render(<AdminScriptRoutes route="/admin/automations/endpoints" onNavigate={vi.fn()} />);
    expect(screen.getByRole("tab", { name: "Endpoints" })).toHaveAttribute("aria-selected", "true");
    rerender(<AdminScriptRoutes route="/admin/automations" onNavigate={vi.fn()} />);
    expect(screen.getByRole("tab", { name: "Automations" })).toHaveAttribute("aria-selected", "true");
  });
});
