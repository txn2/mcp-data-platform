import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithQuery, type SentRequest } from "@/test/applicationHarness";
import { ReadOperationsCard } from "./ReadOperationsCard";

let operations: { method: string; path: string; added_by: string; added_at: string }[];
let catalog: { operation_id: string; method: string; path: string }[];
let sent: SentRequest[];

beforeEach(() => {
  operations = [];
  catalog = [];
  sent = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method, path: url.pathname + url.search, body });
      if (url.pathname.endsWith("/api-route-connections")) return Response.json({ connections: [{ name: "crm", operations: catalog }], total: 1 });
      return Response.json({ operations });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const write = () => sent.find((r) => r.method !== "GET");
const ROUTE = "/api/v1/admin/connection-instances/api/crm/read-operations";

describe("ReadOperationsCard (#2921)", () => {
  it("adds an operation by hand to a connection with no catalog", async () => {
    renderWithQuery(<ReadOperationsCard connectionName="crm" readOnly={false} />);
    expect(await screen.findByText(/^No operations added\./)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: "Add operation" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Add operation" }));
    expect(screen.getByText("This connection has no catalog to choose from.")).toBeInTheDocument();
    expect(screen.getByText(/If it does write, a draft run will write without asking/)).toBeInTheDocument();
    const add = screen.getByRole("button", { name: "Add operation" });
    expect(add).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Path"), { target: { value: " /reports/{id}/search " } });
    fireEvent.click(add);
    await waitFor(() => expect(write()).toEqual({ method: "POST", path: ROUTE, body: { method: "POST", path: "/reports/{id}/search" } }));
  });

  it("adds one from the catalog, offering only methods that write", async () => {
    catalog = [
      { operation_id: "searchReports", method: "POST", path: "/reports/search" },
      { operation_id: "listReports", method: "GET", path: "/reports" },
      { operation_id: "searchContacts", method: "post", path: "/contacts/search" },
    ];
    operations = [{ method: "POST", path: "/contacts/search", added_by: "sam@example.com", added_at: "2026-12-07T10:00:00Z" }];
    renderWithQuery(<ReadOperationsCard connectionName="crm" readOnly={false} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Add operation" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Add operation" }));
    const offered = screen.getByRole("list", { name: "Operations" });
    expect(offered).toHaveTextContent("/reports/search");
    expect(offered.querySelectorAll("li")).toHaveLength(1);
    fireEvent.change(screen.getByLabelText("Operation"), { target: { value: "nothing" } });
    expect(screen.getByText("No operation matches.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Operation"), { target: { value: "searchRep" } });
    fireEvent.click(screen.getByRole("button", { name: /\/reports\/search/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add operation" }));
    await waitFor(() => expect(write()?.body).toEqual({ method: "POST", path: "/reports/search" }));
  });

  it("marks one that left the catalog, and removes it", async () => {
    catalog = [{ operation_id: "searchReports", method: "POST", path: "/reports/search" }];
    operations = [{ method: "POST", path: "/old", added_by: "sam@example.com", added_at: "2026-10-02T10:00:00Z" }];
    renderWithQuery(<ReadOperationsCard connectionName="crm" readOnly={false} />);
    expect(await screen.findByText("Not in the catalog")).toBeInTheDocument();
    expect(screen.getByText("Added by sam@example.com, Oct 2, 2026")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove POST /old" }));
    await waitFor(() => expect(write()).toMatchObject({ method: "DELETE", path: `${ROUTE}?method=POST&path=%2Fold` }));
  });

  it("changes nothing on a read-only deployment", async () => {
    operations = [{ method: "POST", path: "/old", added_by: "sam@example.com", added_at: "2026-10-02T10:00:00Z" }];
    renderWithQuery(<ReadOperationsCard connectionName="crm" readOnly />);
    expect(await screen.findByText("/old")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
