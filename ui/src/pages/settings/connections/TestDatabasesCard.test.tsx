import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import type { TestLeftovers } from "@/api/admin/hooks";
import { mockTestDatabases, mockTestLeftovers } from "@/mocks/handlers/appdb";
import { renderWithQuery } from "@/test/applicationHarness";
import { TestDatabasesCard } from "./TestDatabasesCard";

function serve(left: Partial<TestLeftovers>, removed?: Response) {
  const f = vi.fn(async (_url: string, init?: RequestInit) =>
    init?.method === "POST" ? (removed ?? Response.json({ ...mockTestLeftovers, error: undefined })) : Response.json({ ...mockTestLeftovers, ...left }),
  );
  vi.stubGlobal("fetch", f);
  return f;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("TestDatabasesCard (#2937)", () => {
  it("says none are left over", async () => {
    serve({ connection: "orders-dev" });
    renderWithQuery(<TestDatabasesCard connectionName="acme-shop" readOnly={false} />);
    expect(await screen.findByText("None left over. Tests stop when 20 are.")).toBeInTheDocument();
    expect(screen.getByText("Healthy")).toBeInTheDocument();
    expect(screen.getByText("Tests of this connection use the server of orders-dev.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("lists what could not be removed and why, and removes it", async () => {
    const f = serve({ databases: mockTestDatabases });
    renderWithQuery(<TestDatabasesCard connectionName="acme-shop" readOnly={false} />);
    const alert = await screen.findByTestId("test-databases-alert");
    expect(alert).toHaveTextContent("7 test databases could not be removed. Tests stop when there are 20.".replace(". T", ".T"));
    expect(alert).toHaveTextContent("query_canceled");
    expect(screen.getByText("Needs attention")).toBeInTheDocument();
    expect(screen.getByText(/half removed/)).toBeInTheDocument();
    expect(screen.getByText(/^and 4 more, 2\.8 GiB in all$/)).toBeInTheDocument();
    expect(screen.getByText(/Tried again every 10 minutes\./)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove now" }));
    await waitFor(() => expect(screen.getByText("Healthy")).toBeInTheDocument());
    expect(f.mock.calls.some((c) => String(c[0]).endsWith("/connection-instances/appdb/acme-shop/test-databases/remove"))).toBe(true);
  });

  it("says tests are refused at the limit, and why a removal failed", async () => {
    serve({ databases: mockTestDatabases, stopped: true }, Response.json({ detail: "the server is not answering" }, { status: 502 }));
    renderWithQuery(<TestDatabasesCard connectionName="acme-shop" readOnly={false} />);
    expect(await screen.findByText("Script tests on this server are refused.")).toBeInTheDocument();
    expect(screen.getByText("Tests stopped")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove now" }));
    expect(await screen.findByText("the server is not answering")).toBeInTheDocument();
  });
});
