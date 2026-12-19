import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { AuditEvent, CallRecord } from "@/api/admin/types";

vi.mock("@/api/admin/hooks", () => ({
  useToolSchemas: () => ({ data: { schemas: { api_invoke_endpoint: {} } } }),
  usePersonas: () => ({ data: undefined }),
}));

import { EventDrawer } from "@/components/EventDrawer";
import { CallDetailView } from "@/pages/calls/CallDetailView";

const event: AuditEvent = {
  id: "evt-1",
  timestamp: "2026-12-18T14:20:00Z",
  duration_ms: 412,
  request_id: "req-1",
  session_id: "dps_1",
  user_id: "analyst@example.com",
  tool_name: "api_invoke_endpoint",
  connection: "translate",
  parameters: { connection: "translate", operation_id: "translateText", body: "[REDACTED]" },
  arguments_not_kept: true,
  success: true,
  response_chars: 120,
  request_chars: 40,
  content_blocks: 1,
  transport: "http",
  source: "mcp",
  enrichment_applied: false,
  authorized: true,
};

afterEach(cleanup);

// #3183: the record of a call whose connection does not keep what callers send
// is told from one of a call that sent nothing.
describe("a call whose arguments were not kept", () => {
  it("says so in the event, shows what was kept, and offers no replay", () => {
    render(<EventDrawer event={event} onClose={vi.fn()} onNavigate={vi.fn()} />);
    const note = screen.getByTestId("arguments-not-kept");
    expect(note).toHaveTextContent("Arguments not kept");
    expect(note).toHaveTextContent("The translate connection does not keep what callers send.");
    expect(screen.getByText(/"operation_id": "translateText"/)).toBeInTheDocument();
    expect(screen.getByText("Replay is not offered: there are no arguments to fill in.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Replay in Inspector/ })).not.toBeInTheDocument();
  });

  it("says nothing of replay where none is offered, as on the reader's own session", () => {
    render(<EventDrawer event={event} onClose={vi.fn()} onNavigate={vi.fn()} replayable={false} />);
    expect(screen.getByTestId("arguments-not-kept")).toBeInTheDocument();
    expect(screen.queryByText(/Replay is not offered/)).not.toBeInTheDocument();
  });

  it("shows neither the note nor parameters for a call that sent nothing", () => {
    render(<EventDrawer event={{ ...event, arguments_not_kept: undefined, parameters: undefined }} onClose={vi.fn()} onNavigate={vi.fn()} />);
    expect(screen.queryByTestId("arguments-not-kept")).not.toBeInTheDocument();
    expect(screen.queryByText("Parameters")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Replay in Inspector/ })).toBeInTheDocument();
  });

  it("says so on the call's record", () => {
    const record: CallRecord = {
      id: "call-1", event_id: "evt-1", reference: "mcp:call:evt-1", kind: "api", tool_name: "api_invoke_endpoint",
      connection: "translate", method: "POST", path: "/v1/projects/{project}/translate", operation_id: "translateText",
      targets: [], arguments_not_kept: true, success: true, duration_ms: 412, response_chars: 120, outcome: "ran",
      reuse_count: 0, created_at: "2026-12-18T14:20:00Z",
    };
    render(<CallDetailView record={record} />);
    expect(screen.getByTestId("arguments-not-kept")).toHaveTextContent("The translate connection does not keep what callers send.");
    cleanup();
    render(<CallDetailView record={{ ...record, arguments_not_kept: undefined }} />);
    expect(screen.queryByTestId("arguments-not-kept")).not.toBeInTheDocument();
  });
});
