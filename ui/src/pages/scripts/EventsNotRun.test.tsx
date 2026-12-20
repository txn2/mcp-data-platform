import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { EventsNotRunBadge } from "./EventsNotRun";
import { formatWhen } from "./runFormat";
import { ScriptHandlers } from "./ScriptHandlers";

const contract = { id: "s1", name: "order-intake", owner_email: "a@example.com", status: "active", enabled: true, params: [], version: 8 } as unknown as ScriptContract;

const needs = "the script needs a value for `region`, and an event gives it none; give `region` a default in the script";
const notRun = { count: 3, event_id: "evt_7c1e90", received_at: "2026-12-19T14:14:00Z", reason: needs };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function serve(over: Record<string, unknown>) {
  signIn("a@example.com", false);
  const handler = { handler: "wh1", kind: "webhook", type: "webhook", name: "order-intake", event_source: "orders-intake", enabled: true, ...over };
  vi.stubGlobal("fetch", vi.fn(async () => Response.json({ handlers: [handler], add: [], sources: [], max_per_kind: 20 })));
  renderWithQuery(<ScriptHandlers scriptId="s1" contract={contract} />);
}

describe("events that started no run (#3193)", () => {
  it("says on the row how many, the last one, when and why, in place of cannot run", async () => {
    serve({ events_not_run: notRun, cannot_run: needs });
    const alert = await screen.findByTestId("events-not-run");
    expect(alert).toHaveTextContent("3 events started no run");
    expect(alert).toHaveTextContent(`The last, evt_7c1e90, arrived ${formatWhen(notRun.received_at)}.`);
    expect(alert).toHaveTextContent("The script needs a value for region, and an event gives it none; give region a default in the script.");
    expect(screen.queryByTestId("handler-cannot-run")).toBeNull();
    expect(screen.getByText("On")).toBeInTheDocument();
  });

  it("counts one event as one", async () => {
    serve({ events_not_run: { ...notRun, count: 1, reason: "the script is disabled" } });
    expect(await screen.findByText("1 event started no run")).toBeInTheDocument();
  });

  it("is gone once a run starts", async () => {
    serve({});
    expect(await screen.findByText("On")).toBeInTheDocument();
    expect(screen.queryByTestId("events-not-run")).toBeNull();
  });

  it("is a badge in the list of every handler", () => {
    render(<EventsNotRunBadge notRun={notRun} />);
    expect(screen.getByText("3 events not run")).toBeInTheDocument();
    cleanup();
    render(<EventsNotRunBadge notRun={undefined} />);
    expect(screen.queryByTestId("events-not-run-badge")).toBeNull();
  });
});
