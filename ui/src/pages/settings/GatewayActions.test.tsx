import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

vi.mock("@/api/admin/hooks", () => ({
  useTestGatewayConnection: vi.fn(),
  useRefreshGatewayConnection: vi.fn(),
  useEnrichmentRules: vi.fn(),
}));

import { useRefreshGatewayConnection, useTestGatewayConnection } from "@/api/admin/hooks";
import { GatewayActionBar } from "./GatewayActions";

/** answering renders the bar over a test that answers with body. */
function answering(body: { healthy: boolean; error?: string }) {
  vi.mocked(useTestGatewayConnection).mockReturnValue({
    mutateAsync: () => Promise.resolve(body),
    isPending: false,
  } as unknown as ReturnType<typeof useTestGatewayConnection>);
  render(<GatewayActionBar connectionName="crm" connectionConfig={{}} onOpenRules={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
}

beforeEach(() => {
  vi.mocked(useRefreshGatewayConnection).mockReturnValue({
    mutateAsync: vi.fn(),
    isPending: false,
  } as unknown as ReturnType<typeof useRefreshGatewayConnection>);
});

describe("GatewayActionBar", () => {
  it("says a connection waiting for a secret's value was not tested (#3199)", async () => {
    answering({ healthy: false, error: "Not tested: crm-key has no value yet" });
    expect(await screen.findByRole("status")).toHaveTextContent("Not tested: crm-key has no value yet");
    expect(screen.queryByText("Failed")).not.toBeInTheDocument();
  });

  it("says why any other test failed", async () => {
    answering({ healthy: false, error: "connection refused" });
    expect(await screen.findByText("Failed")).toBeInTheDocument();
    expect(screen.getByText("connection refused")).toBeInTheDocument();
  });
});
