import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ScriptRunHistory } from "./ScriptRunHistory";

// The runs one event started, one in each environment (#3255), through the
// run history and the real hooks.

function run(id: string, environment?: string) {
  return {
    id, script_id: "s1", status: "succeeded", trigger: "event", version: environment === "dev" ? 9 : 8, attempt: 1,
    fire_time: "2026-12-22T09:00:00Z", scheduled_for: "2026-12-22T09:00:00Z", finished_at: "2026-12-22T09:00:02Z",
    created_at: "2026-12-22T09:00:00Z", duration_ms: 2_000, output_count: 0,
    ...(environment ? { environment } : {}),
  };
}

function history(runs: Record<string, unknown>[]) {
  vi.stubGlobal("fetch", vi.fn(async () => Response.json({ data: runs, total: runs.length })));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ScriptRunHistory scriptId="s1" onNavigate={vi.fn()} mayChange />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the environment each run executed in", () => {
  it("is a column naming each run's environment", async () => {
    history([run("r-prod", "prod"), run("r-dev", "dev")]);
    expect(await screen.findByRole("columnheader", { name: "Environment" })).toBeInTheDocument();
    expect(screen.getAllByTestId("run-environment").map((b) => b.textContent)).toEqual(["prod", "dev"]);
  });

  it("is no column for a script no application holds", async () => {
    history([run("r-1")]);
    await screen.findAllByRole("row");
    expect(screen.queryByRole("columnheader", { name: "Environment" })).not.toBeInTheDocument();
  });
});
