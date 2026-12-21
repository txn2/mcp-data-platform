import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { scriptHandlers } from "@/mocks/handlers/scripts";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { ScriptRun } from "@/api/portal/hooks/scripts";
import { ScriptRunHistory } from "./ScriptRunHistory";
import { planProduced, runStatusLabel, runStatusVariant, successRate, summarize } from "./runFormat";

// A planned run in its script's history (#2438): what it planned, who was
// asked, and the run that sent it, each linking to the next.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(onNavigate = vi.fn(), approvals = approvalHandlers) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const res = await getResponse([...approvals, ...scriptHandlers], new Request(new URL(input, window.location.origin), init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  signIn("sam@example.com", true);
  renderWithQuery(<ScriptRunHistory scriptId="script-008" onNavigate={onNavigate} />);
  return onNavigate;
}

// rowOf is the row whose run was triggered or produced as text says.
async function rowOf(text: RegExp, at = 0): Promise<HTMLElement> {
  await screen.findAllByText("Schedule · v5");
  return screen.getAllByRole("row", { name: text })[at]!;
}

async function steps(row: HTMLElement): Promise<HTMLElement> {
  fireEvent.click(row);
  return screen.findByTestId("run-plan");
}

describe("a planned run in the history", () => {
  it("says what each run planned and sent", async () => {
    open();
    await rowOf(/Waiting for approval/);
    const rows = screen.getAllByRole("row").slice(1).map((r) => within(r).getAllByRole("cell").pop()!.textContent);
    expect(rows).toEqual([
      "Plan of 6 calls",
      "5 calls sent",
      "Plan of 5 calls",
      "Plan of 5 calls",
      "Plan of 5 calls",
      "3 of 5 calls sent",
      expect.stringContaining("Call 4 of 5, addMembers on acme-mailing, failed"),
      "5 calls sent, plan of 2 more",
      "1 call sent",
    ]);
    expect(screen.getByText("75%")).toBeInTheDocument();
    expect(screen.getByText("2 waiting")).toBeInTheDocument();
  });

  it("puts each status beside its time on a phone", async () => {
    vi.stubGlobal("innerWidth", 390);
    open();
    await rowOf(/Waiting for approval/);
    expect(screen.queryByRole("columnheader", { name: "Status" })).not.toBeInTheDocument();
    const cells = within(screen.getAllByRole("row")[1]!).getAllByRole("cell");
    expect(cells).toHaveLength(3);
    expect(cells[0]).toHaveTextContent("Waiting for approval");
  });

  it("follows a waiting run to its request", async () => {
    const onNavigate = open();
    const chain = await steps(await rowOf(/Waiting for approval/));
    await waitFor(() => expect(chain).toHaveTextContent("Planned 6 calls and 2,501 items to acme-mailing. Nothing was sent."));
    fireEvent.click(within(chain).getByRole("button", { name: "dana@example.com or an administrator" }));
    expect(onNavigate).toHaveBeenCalledWith("/approvals/apr_plan_exact");
  });

  it("follows an approved run to the run that sent it, and back", async () => {
    const onNavigate = open();
    const chain = await steps(await rowOf(/approved/));
    await waitFor(() => expect(chain).toHaveTextContent("Approved by dana@example.com"));
    await waitFor(() => expect(chain).toHaveTextContent("Run sr_90ab3e sent all 5 calls in 14.0s succeeded"));
    fireEvent.click(within(chain).getByRole("button", { name: "sr_90ab3e" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-008/runs/sr_90ab3e");
    fireEvent.click(screen.getByRole("button", { name: "sr_81ff20" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-008/runs/sr_81ff20");
  });

  it("says who declined it and why, that nobody answered, and how far a second run got", async () => {
    open();
    const declined = await steps(await rowOf(/declined/));
    await waitFor(() => expect(declined).toHaveTextContent(/Declined by dana@example.com, .+: “Use the test list first.”/));
    const expired = await steps(await rowOf(/expired/));
    expect(expired).toHaveTextContent("Expired. Nobody decided it in time.");
    const again = await steps(await rowOf(/Waiting for approval/, 1));
    expect(again).toHaveTextContent("Reached what was approved, 5 calls and 2,500 items, and asked again for 2 calls and 1,000 items.");
    const under = await steps(await rowOf(/1 call sent/));
    expect(under).toHaveTextContent("Planned 1 call and 400 items, under every limit, then sent it.");
  });

  it("tells a reader who may not read the request what came of it", async () => {
    open(vi.fn(), []);
    const chain = await steps(await rowOf(/declined/));
    expect(chain).toHaveTextContent("Planned 5 calls and 2,500 items. Nothing was sent.");
    expect(chain).toHaveTextContent("Declined");
    expect(chain).not.toHaveTextContent("dana@example.com");
  });
});

describe("the words of a planned run", () => {
  const run = (status: string, plan?: ScriptRun["plan"]) => ({ status, plan }) as ScriptRun;
  it("names its status", () => {
    expect([runStatusLabel("waiting"), runStatusVariant("waiting")]).toEqual(["Waiting for approval", "warning"]);
    expect([runStatusVariant("approved"), runStatusVariant("declined"), runStatusVariant("expired")]).toEqual(["success", "danger", "muted"]);
  });
  it("says nothing for a run no policy planned", () => {
    expect(planProduced(run("succeeded"))).toBe("");
    expect(planProduced(run("failed", { calls: 5, items: 2500, sent: 0, sent_items: 0 }))).toBe("0 of 5 calls sent");
  });
  it("counts a run nobody approved as neither a success nor a failure", () => {
    const at = (s: string) => ({ ...run(s), id: s, duration_ms: 0 });
    const s = summarize([at("waiting"), at("declined"), at("approved"), at("failed")]);
    expect([s.waiting, s.unapproved, s.succeeded, successRate(s)]).toEqual([1, 1, 1, 50]);
    expect(successRate(summarize([at("waiting")]))).toBeUndefined();
  });
});
