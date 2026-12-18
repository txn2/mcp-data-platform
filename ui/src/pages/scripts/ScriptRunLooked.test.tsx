import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ScriptRunHistory } from "./ScriptRunHistory";

// A failed run marked as looked at (#3170), through the run history as a
// person reads it and the real hooks, over a server that keeps one failed run.

const NOTE = "The query passed the limit. <b>Split it</b> by warehouse.";

let run: Record<string, unknown>;
let puts: { url: string; body: unknown }[];
let refuse: string | null;

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

beforeEach(() => {
  puts = [];
  refuse = null;
  run = {
    id: "run-1", script_id: "s1", status: "failed", trigger: "schedule", version: 12, attempt: 1,
    fire_time: "2026-12-17T02:00:00Z", scheduled_for: "2026-12-17T02:00:00Z", finished_at: "2026-12-17T02:00:30Z",
    created_at: "2026-12-17T02:00:00Z", duration_ms: 30_000, output_count: 0, error: "canceling statement due to statement timeout",
    metrics: { steps: 1_204, duration_ms: 30_000, queries: 3, exports: 0 },
  };
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (init?.method === "PUT") {
      const body = JSON.parse(String(init.body)) as { note: string };
      puts.push({ url, body });
      if (refuse) return json(403, { detail: refuse });
      run = { ...run, looked_at: "2026-12-17T09:24:00Z", looked_by: "lee@example.com", looked_note: body.note };
      return json(200, run);
    }
    if (url.endsWith("/posts")) return json(200, { posts: [] });
    if (url.endsWith("/runs/run-1")) return json(200, run);
    return json(200, { data: [run], total: 1 });
  }));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function history(mayChange: boolean) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ScriptRunHistory scriptId="s1" openRunId="run-1" onNavigate={vi.fn()} mayChange={mayChange} />
    </QueryClientProvider>,
  );
}

describe("a failed run somebody looked at", () => {
  it("is marked with a note, and then says who, when and what they found", async () => {
    history(true);
    fireEvent.click(await screen.findByRole("button", { name: "Mark as looked at" }));
    expect(screen.queryByText("looked at")).not.toBeInTheDocument();
    expect(screen.getByText(/Everyone who can open this run reads it/)).toBeInTheDocument();
    const note = screen.getByLabelText("What did you find?");
    const save = screen.getByRole("button", { name: "Save" });
    fireEvent.change(note, { target: { value: "   " } });
    expect(save).toBeDisabled();
    fireEvent.change(note, { target: { value: `  ${NOTE}  ` } });
    fireEvent.click(save);

    const box = await screen.findByTestId("run-looked-at");
    expect(box).toHaveTextContent("Looked at by lee@example.com");
    expect(box).toHaveTextContent(NOTE);
    expect(box.querySelector("b")).toBeNull();
    expect(puts).toEqual([{ url: expect.stringContaining("/scripts/s1/runs/run-1/looked"), body: { note: NOTE } }]);
    expect(screen.queryByRole("button", { name: "Mark as looked at" })).not.toBeInTheDocument();
    // The history row is read again and tagged.
    await waitFor(() => expect(screen.getByText("looked at")).toBeInTheDocument());
    expect(screen.getByText("failed")).toBeInTheDocument();
  });

  it("says why a note was refused, and cancels", async () => {
    refuse = "only the script's owner or an administrator marks its runs";
    history(true);
    fireEvent.click(await screen.findByRole("button", { name: "Mark as looked at" }));
    fireEvent.change(screen.getByLabelText("What did you find?"), { target: { value: "Split it." } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refuse);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("What did you find?")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Mark as looked at" }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("offers nothing to a reader who cannot change the script, and nothing on a run that succeeded", async () => {
    history(false);
    await screen.findByText(/1204 steps/);
    expect(screen.queryByRole("button", { name: "Mark as looked at" })).not.toBeInTheDocument();
    cleanup();
    run = { ...run, status: "succeeded", error: undefined };
    history(true);
    await screen.findByText(/1204 steps/);
    expect(screen.queryByRole("button", { name: "Mark as looked at" })).not.toBeInTheDocument();
  });

  it("says who and when to a reader the run is withheld from", async () => {
    run = { ...run, withheld: true, looked_at: "2026-12-17T09:24:00Z", looked_by: "lee@example.com" };
    history(false);
    expect(await screen.findByTestId("run-looked-at")).toHaveTextContent(/^Looked at by lee@example.com \S/);
  });
});
