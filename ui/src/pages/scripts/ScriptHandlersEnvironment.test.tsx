import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ScriptHandlers } from "./ScriptHandlers";

const contract = { id: "s1", name: "orders-sync", owner_email: "a@example.com", status: "active", enabled: true, params: [], version: 3 } as unknown as ScriptContract;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function serve(handlers: Record<string, unknown>[], environments: string[] = []) {
  signIn("a@example.com", false);
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => Response.json({ handlers, add: [], sources: [], max_per_kind: 20, environments })),
  );
  renderWithQuery(<ScriptHandlers scriptId="s1" contract={contract} />);
}

const schedule = (id: string, environment?: string) => ({
  handler: id,
  kind: "schedule",
  type: "schedule",
  name: "orders-sync",
  cron: "*/5 * * * *",
  timezone: "UTC",
  enabled: true,
  ...(environment ? { environment } : {}),
});

describe("schedule rows name their environment (#3030)", () => {
  it("reads the same schedule in dev and in prod as two rows", async () => {
    serve([schedule("h-dev", "dev"), schedule("h-prod", "prod")], ["dev", "prod"]);

    const rows = await screen.findAllByTestId("handler-row");
    expect(rows).toHaveLength(2);
    const tags = screen.getAllByTestId("handler-environment").map((t) => t.textContent);
    expect(tags).toEqual(["dev", "prod"]);
  });

  it("shows no environment for a schedule of a script no application holds", async () => {
    serve([schedule("h1")]);

    await screen.findAllByTestId("handler-row");
    expect(screen.queryByTestId("handler-environment")).toBeNull();
  });
});

describe("webhook rows name their environment (#3255)", () => {
  const webhook = (id: string, environment?: string) => ({
    handler: id,
    kind: "webhook",
    type: "webhook",
    name: "orders-sync",
    event_source: "orders",
    enabled: true,
    ...(environment ? { environment } : {}),
  });

  it("reads one source in dev and in the last as two rows, the last named", async () => {
    serve([webhook("w-dev", "dev"), webhook("w-last")], ["dev", "prod"]);

    const rows = await screen.findAllByTestId("handler-row");
    expect(rows).toHaveLength(2);
    const tags = screen.getAllByTestId("handler-environment").map((t) => t.textContent);
    expect(tags).toEqual(["dev", "prod"]);
  });
});
