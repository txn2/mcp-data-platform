import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastRunLabel } from "./ScriptRow";
import { runBadge, runStatusLabel } from "./runFormat";
import { ScriptHandlers } from "./ScriptHandlers";

const contract = { id: "s1", name: "totals", owner_email: "a@example.com", status: "active", enabled: true, params: [], version: 14 } as unknown as ScriptContract;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function serve(over: Record<string, unknown>) {
  signIn("a@example.com", false);
  const handler = { handler: "h1", kind: "schedule", type: "schedule", name: "totals", cron: "0 2 * * *", timezone: "UTC", enabled: true, ...over };
  vi.stubGlobal("fetch", vi.fn(async () => Response.json({ handlers: [handler], add: [], sources: [], max_per_kind: 20 })));
  renderWithQuery(<ScriptHandlers scriptId="s1" contract={contract} />);
}

describe("a schedule that cannot run (#2936)", () => {
  it("says so and why without opening the row", async () => {
    serve({ cannot_run: "environment prod runs released versions only", last_fire_at: "2026-12-02T02:00:00Z" });
    const alert = await screen.findByTestId("handler-cannot-run");
    expect(alert).toHaveTextContent("The schedule cannot run.");
    expect(alert).toHaveTextContent("Environment prod runs released versions only. It has not run since");
    expect(screen.getByText("Cannot run")).toBeInTheDocument();
  });

  it("says nothing of one that is off, and names the version one runs", async () => {
    serve({ cannot_run: "retired", enabled: false });
    expect(await screen.findByText("Off")).toBeInTheDocument();
    expect(screen.queryByTestId("handler-cannot-run")).toBeNull();
    cleanup();
    serve({ runs_version: 14 });
    fireEvent.click(await screen.findByRole("button", { name: /On$/ }));
    expect(screen.getByText("Runs version 14.")).toBeInTheDocument();
  });

  it("reads a refused run apart from a failed one", () => {
    expect(runStatusLabel("failed", "refused")).toBe("refused");
    expect(runStatusLabel("failed", "script")).toBe("failed");
    expect(runBadge({ status: "failed", cause: "refused" })).toEqual({ label: "refused", variant: "danger" });
    expect(lastRunLabel({ status: "failed", cause: "refused" } as Parameters<typeof lastRunLabel>[0])).toBe("Cannot run");
    expect(lastRunLabel({ status: "succeeded" } as Parameters<typeof lastRunLabel>[0])).toBe("succeeded");
  });
});
