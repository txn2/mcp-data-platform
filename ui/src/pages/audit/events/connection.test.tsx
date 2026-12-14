import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { EventsTab } from "../tabs/EventsTab";

const asked: string[] = [];

vi.mock("@/api/admin/client", async (original) => ({
  ...(await original<typeof import("@/api/admin/client")>()),
  apiFetch: vi.fn(async (path: string) => {
    asked.push(path);
    if (path.startsWith("/audit/events/filters")) {
      return { users: [], tools: [], toolkit_kinds: [], connections: ["warehouse", "crm-api"], sources: [] };
    }
    if (path.startsWith("/audit/events")) return { data: [], total: 0, page: 1, per_page: 20 };
    return { tools: [] };
  }),
}));

afterEach(cleanup);

describe("the connection facet on the events table", () => {
  it("lists the connections present by name and asks for the one chosen", async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <EventsTab />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(asked.some((p) => p.startsWith("/audit/events/filters"))).toBe(true));
    expect(asked.some((p) => p.includes("connection="))).toBe(false);

    // Opened from the keyboard: jsdom has no PointerEvent (see ui/README.md).
    await waitFor(() => {
      fireEvent.keyDown(screen.getByLabelText("Filter by connection"), { key: "Enter" });
      expect(screen.getAllByRole("option")).toHaveLength(3);
    });
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual([
      "All Connections",
      "crm-api",
      "warehouse",
    ]);

    fireEvent.click(screen.getByRole("option", { name: "crm-api" }));
    await waitFor(() =>
      expect(asked.some((p) => p.startsWith("/audit/events?") && p.includes("connection=crm-api"))).toBe(true),
    );
  });
});
