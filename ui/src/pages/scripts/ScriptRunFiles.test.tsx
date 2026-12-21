import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { getResponse } from "msw";
import type { ScriptRun } from "@/api/portal/hooks/scripts";
import { mockFileRuns } from "@/mocks/data/fileVersions";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { scriptHandlers } from "@/mocks/handlers/scripts";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { runProduced } from "./runFormat";
import { ScriptRunHistory } from "./ScriptRunHistory";

// A run started by a new version of a file, and one that waits for the version
// it needs to be approved (#2439).

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

async function open() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const res = await getResponse([...approvalHandlers, ...scriptHandlers], new Request(new URL(input, window.location.origin), init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  signIn("sam@example.com", true);
  const onNavigate = vi.fn();
  renderWithQuery(<ScriptRunHistory scriptId="script-007" onNavigate={onNavigate} />);
  await screen.findByText("New version of query-templates.sql, v7 · automation v1");
  return onNavigate;
}

async function steps(status: RegExp): Promise<HTMLElement[]> {
  fireEvent.click(screen.getByRole("row", { name: status }));
  const list = await screen.findByTestId("run-file");
  return within(list).getAllByRole("listitem");
}

describe("a data event's runs", () => {
  it("names the version that started each, and what each came to", async () => {
    const onNavigate = await open();
    const rows = screen.getAllByRole("row").slice(1).map((r) => within(r).getAllByRole("cell").pop()!.textContent);
    expect(rows).toEqual(["", "Read query-templates.sql v6", "", ""]);
    const next = screen.getByRole("row", { name: /succeeded/i });
    expect(next).toHaveTextContent("Approval of sr_22be01");
    expect(next).toHaveTextContent("· v1");
    fireEvent.click(within(next).getByRole("button", { name: "sr_22be01" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-007/runs/sr_22be01");
  });

  it("says what a waiting run needs and who is asked", async () => {
    const onNavigate = await open();
    const [needs, waits, ...rest] = await steps(/Waiting for approval/);
    expect(needs).toHaveTextContent("Needs query-templates.sql version 7 approved");
    await screen.findByRole("button", { name: "dana@example.com, operations or an administrator" });
    expect(waits).toHaveTextContent(/^Waiting for dana@example\.com, operations or an administrator until 12\/27\/2026/);
    expect(rest).toEqual([]);
    fireEvent.click(within(needs!).getByRole("button", { name: "query-templates.sql" }));
    expect(onNavigate).toHaveBeenCalledWith("/resources/res-009");
    fireEvent.click(within(waits!).getByRole("button"));
    expect(onNavigate).toHaveBeenCalledWith("/approvals/apr_file_v7");
  });

  it("follows an approved one to the run that read the version", async () => {
    const onNavigate = await open();
    const [needed, answer, next] = await steps(/v6 .*approved/i);
    expect(needed).toHaveTextContent("Needed query-templates.sql version 6 approved");
    await screen.findByText(/by dana@example\.com, 12\/18\/2026/);
    expect(answer).toHaveTextContent(/^Approved by dana@example\.com/);
    expect(next).toHaveTextContent("Run sr_90ff13 started succeeded");
    fireEvent.click(within(next!).getByRole("button", { name: "sr_90ff13" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-007/runs/sr_90ff13");
  });

  it("says why a declined one went no further", async () => {
    await open();
    const [, answer, next] = await steps(/declined/i);
    await screen.findByText(/The store join is missing\./);
    expect(answer).toHaveTextContent(/^Declined by dana@example\.com, 12\/3\/2026/);
    expect(next).toBeUndefined();
  });
});

describe("what a run came to", () => {
  const read = mockFileRuns.find((r) => r.status === "succeeded")!;
  const run = (over: Partial<ScriptRun>): ScriptRun => ({ ...read, ...over });

  it("names every approved version read, then what it wrote", () => {
    const files = [...read.files!, { reference: "mcp:asset:a1", name: "Store map", version: 2, approved: true }];
    expect(runProduced(run({ files, output_count: 2 }))).toBe("Read query-templates.sql v6, Store map v2, 2 outputs");
    expect(runProduced(run({ files: undefined, output_count: 1 }))).toBe("1 output");
    expect(runProduced(run({ files: undefined }))).toBe("nothing");
    expect(runProduced(run({ status: "failed" }))).toBe("nothing");
  });
});
