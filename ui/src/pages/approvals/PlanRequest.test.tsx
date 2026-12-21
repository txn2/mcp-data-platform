import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { renderWithQuery, signIn, type SentRequest } from "@/test/applicationHarness";
import { ApprovalOpenPage, ApprovalsPage } from "./ApprovalsPage";
import { mayDecide } from "./DecideRequest";
import { requestTitle } from "./ApprovalViews";
import { shortened } from "./PlanRequest";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";

// A planned run's request (#2438): the approver sees every operation, its
// counts and each recorded call before deciding, and a decided one says what
// was sent.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function serve(): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body });
      const res = await getResponse(approvalHandlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

async function open(id: string, email = "admin@example.com", admin = true, onNavigate = vi.fn()) {
  const sent = serve();
  signIn(email, admin);
  renderWithQuery(<ApprovalOpenPage id={id} onNavigate={onNavigate} />);
  return { card: await screen.findByTestId(`approval-${id}`), sent, onNavigate };
}

describe("a planned run's request", () => {
  it("shows who asked, what held it, every operation and each recorded call", async () => {
    const { card, onNavigate } = await open("apr_plan_exact");
    expect(card).toHaveTextContent("audience-export on acme-mailing");
    expect(card).toHaveTextContent("sam@example.com, as marketing");
    expect(card).toHaveTextContent("audience-limit: “2,500 addresses in one run is over the limit of 1,000”");
    expect(card).toHaveTextContent("dana@example.com, or an administrator");
    expect(card).toHaveTextContent("6calls");
    expect(card).toHaveTextContent("2,501items");
    const rows = within(within(card).getByRole("table")).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("addMembersPOST /lists/{id}/membersacme-mailing52,500");
    expect(rows[2]).toHaveTextContent("sendCampaign");
    expect(within(card).getByTestId("plan-rule")).toHaveTextContent(
      "These calls were recorded and cannot be changed. Approving sends exactly these, in this order, as sam@example.com.",
    );

    const sample = within(card).getByTestId("plan-sample");
    await waitFor(() => expect(sample).toHaveTextContent("call 1 of 6 to addMembers"));
    expect(sample).toHaveTextContent("… 498 more");
    expect(sample).toHaveTextContent("{{secret:mailing-key}}");
    expect(sample).not.toHaveTextContent("m499@example.com");
    fireEvent.click(within(sample).getByRole("button", { name: "Show the whole call" }));
    expect(sample).toHaveTextContent("m499@example.com");
    fireEvent.change(within(sample).getByRole("combobox", { name: "Recorded call" }), { target: { value: "6" } });
    await waitFor(() => expect(sample).toHaveTextContent("call 6 of 6 to sendCampaign"));

    fireEvent.click(within(card).getByRole("button", { name: "sr_7d02c1" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-008/runs/sr_7d02c1");
    fireEvent.click(within(card).getByRole("button", { name: "audience-export" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-008");
  });

  it("says how far a run that has to run again may go", async () => {
    const { card } = await open("apr_plan_rerun");
    expect(within(card).getByTestId("plan-rule")).toHaveTextContent(
      "This automation needs its calls' answers, so approving runs it again. It may send up to 5 calls and 2,750 items. Past that it stops and asks again.",
    );
  });

  it("says why there is no sample where a connection keeps nothing", async () => {
    const { card, sent } = await open("apr_plan_unkept");
    expect(within(card).getByTestId("plan-rule")).toHaveTextContent(
      "Acme-payroll does not keep what callers send, so there is no sample. Approving runs the automation again, up to 3 calls and 310 items.",
    );
    expect(within(card).queryByTestId("plan-sample")).not.toBeInTheDocument();
    expect(sent.some((s) => s.path.includes("/plan/"))).toBe(false);
  });

  it("says what each way a request ends came to", async () => {
    const cases: [string, string[]][] = [
      ["apr_plan_sent", ["Approved", "5 calls, 2,500 items", "By dana@example.com", "Run sr_90ab3e sent all 5 calls."]],
      ["apr_plan_declined", ["Declined", "“Use the test list first.” Nothing was sent."]],
      ["apr_plan_withdrawn", ["Withdrawn", "sam@example.com withdrew this request. Nothing was sent."]],
      ["apr_plan_expired", ["Expired", "Nobody decided it in time. Nothing was sent."]],
      ["apr_plan_partway", ["3 of 5 calls were sent", "Run sr_90ab3f stopped: call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422. Nothing is sent again on its own."]],
      ["apr_plan_limit", ["Stopped at 5 calls", "asked again for the rest: open that request."]],
    ];
    for (const [id, texts] of cases) {
      const { card, onNavigate } = await open(id);
      for (const text of texts) expect(card).toHaveTextContent(text);
      expect(within(card).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
      if (id === "apr_plan_limit") {
        fireEvent.click(within(card).getByRole("button", { name: "open that request" }));
        expect(onNavigate).toHaveBeenCalledWith("/approvals/apr_plan_rerun");
      }
      cleanup();
    }
  });

  it("lets a named approver decline it with a comment for who asked", async () => {
    const { card, sent } = await open("apr_plan_exact", "dana@example.com", false);
    expect(card).toHaveTextContent("Sent to sam@example.com.");
    fireEvent.change(within(card).getByLabelText("Comment"), { target: { value: "Use the test list first." } });
    fireEvent.click(within(card).getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(card).toHaveTextContent("Nothing was sent."));
    expect(sent.find((s) => s.method === "POST")).toEqual({
      method: "POST",
      path: "/api/v1/portal/approvals/apr_plan_exact/decide",
      body: { decision: "deny", comment: "Use the test list first." },
    });
  });

  it("lets who asked withdraw it, and offers a stranger nothing", async () => {
    const { card, sent } = await open("apr_plan_rerun", "sam@example.com", false);
    expect(within(card).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
    fireEvent.click(within(card).getByRole("button", { name: "Withdraw request" }));
    await waitFor(() => expect(card).toHaveTextContent("sam@example.com withdrew this request."));
    expect(sent.find((s) => s.method === "POST")?.body).toEqual({ decision: "withdraw", comment: "" });
    cleanup();

    const other = await open("apr_plan_unkept", "eve@example.com", false);
    expect(within(other.card).queryByRole("button", { name: "Withdraw request" })).not.toBeInTheDocument();
    expect(within(other.card).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
  });

  it("filters the queue to plans, and to the ones that expired", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ApprovalsPage onNavigate={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: "plan" } });
    fireEvent.change(screen.getByLabelText("Status"), { target: { value: "expired" } });
    expect(await screen.findByTestId("approval-apr_plan_expired")).toBeInTheDocument();
    expect(sent[sent.length - 1]?.path).toContain("status=expired&kind=plan");
  });
});

describe("the words of a plan", () => {
  const plan = { subject_kind: "plan", script_name: "audience-export", connection: "acme-mailing", requester_email: "sam@example.com", approvers: ["dana@example.com", "leads"] };
  it("names one in a list", () => {
    const r = { ...plan, plan: { calls: 1, items: 1200 } } as unknown as ApprovalRequest;
    expect(requestTitle(r)).toBe("audience-export on acme-mailing: 1 call, 1,200 items");
  });
  it("is decided by whoever its policies named, never by who asked", () => {
    const r = plan as unknown as ApprovalRequest;
    expect(mayDecide(r, false, "dana@example.com", "")).toBe(true);
    expect(mayDecide(r, false, "eve@example.com", "leads")).toBe(true);
    expect(mayDecide(r, false, "sam@example.com", "leads")).toBe(false);
    expect(mayDecide(r, true, "sam@example.com", "")).toBe(true);
  });
  it("shortens each long list of a call, and leaves the rest as it was written", () => {
    expect(shortened('{"n":1.50}')).toBe('{"n":1.50}');
    expect(shortened("n\n1\n")).toBe("n\n1\n");
    expect(shortened(JSON.stringify({ a: [1, 2, 3, 4], b: [[5, 6, 7, 8, 9]] }))).toMatch(/1,\s+2,\s+… 2 more[\s\S]+5,\s+6,\s+… 3 more/);
  });
});
