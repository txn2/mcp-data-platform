import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Toasts } from "@/components/ui/toast";
import { redirectFor } from "@/lib/portalRoutes";
import { hushToast } from "@/lib/toast";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { sitePageHandlers } from "@/mocks/handlers/site";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { RequestPage } from "./RequestPage";

const API = "/api/v1/portal";
const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ detail, status, ...more }, { status });

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  act(() => hushToast());
  localStorage.removeItem("mock-persona");
  vi.unstubAllGlobals();
});

function open(id: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...approvalHandlers, ...sitePageHandlers, ...sharedHandlers);
  renderAt(`/approvals/${id}`, ({ currentPath, onNavigate }) => <><RequestPage key={currentPath} id={currentPath.split("/")[2]!} onNavigate={onNavigate} /><Toasts /></>);
  return sent;
}
const heading = (name: RegExp | string, level = 1) => screen.findByRole("heading", { level, name });
const start = async (name: "Approve…" | "Decline…") => {
  fireEvent.click((await screen.findAllByRole("button", { name }))[0]!);
  return screen.findByRole("dialog");
};

describe("One request (#3332)", () => {
  it("says who it is assigned to, above the buttons, and leaves those to everybody who may decide (#3600)", async () => {
    open("apr_release_store");
    expect(await screen.findByText("Assigned to you")).toBeInTheDocument();
    expect(screen.getByText("You own this site.")).toBeInTheDocument();
    cleanup();
    open("apr_call_one");
    expect(await screen.findByText("Assigned to Administrators")).toBeInTheDocument();
    cleanup();
    const page = { id: "r1", type: "site_public", asks: "Make “fair” public", status: "pending", requested_by: "lee@example.com", created_at: "2026-12-26T10:00:00Z", can_decide: true, can_withdraw: false, queue: { position: 0, total: 0 }, facts: { now: {}, done: false }, words: { approve: [], decline: "" }, request: { site_name: "fair" }, waits_on: { people: ["marcus.johnson@example.com"], why: "owner", owned: "site" } };
    open("r1", http.get(`${API}/approvals/r1/page`, () => HttpResponse.json(page)));
    expect(await screen.findByText("Assigned to Marcus Johnson")).toBeInTheDocument();
    expect(screen.getByText("They own this site.")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Approve…" }).length).toBeGreaterThan(0);
  });

  it("says what a yes does, and that it does not carry a release out", async () => {
    const sent = open("apr_release_store");
    await heading("Put release 41 of “marketing” on production");
    expect(screen.getByText(/It is not done automatically/)).toBeInTheDocument();
    const dialog = await start("Approve…");
    expect(dialog).toHaveTextContent("An approval cannot be undone.");
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Go ahead." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    const said = await heading("Approved", 2);
    await waitFor(() => expect(said).toHaveFocus());
    expect(sent.find((r) => r.path.endsWith("/apr_release_store/approve"))?.body).toEqual({ note: "Go ahead." });
    expect(screen.getByText(/Not completed yet\./)).toBeInTheDocument();
    // Only who asked can carry it out.
    expect(screen.queryByRole("button", { name: "Release now" })).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: /Next request: Allow 5 more/ }));
    await heading(/Allow 5 more “addSubscribers” calls/);
  });

  it("lists the changed files of a release, and opens what changed in one", async () => {
    open("apr_mine_release");
    fireEvent.click(await screen.findByRole("button", { name: "index.html" }));
    expect(await screen.findByRole("dialog", { name: "Changes in index.html" })).toBeInTheDocument();
    expect(await screen.findByText(/added, \d+ removed/)).toBeInTheDocument();
  });

  it("lets who asked carry out what was approved", async () => {
    const sent = open("apr_mine_release");
    fireEvent.click(await screen.findByRole("button", { name: "Release now" }));
    await screen.findByText("Done");
    expect(sent.some((r) => r.path.endsWith("/sites/marketing/requests/apr_mine_release/carry-out"))).toBe(true);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Release now" })).toBeNull());
  });

  it("allows fewer calls, for the time that is chosen", async () => {
    const sent = open("apr_call_subscribers");
    const dialog = await start("Approve…");
    fireEvent.change(within(dialog).getByRole("textbox", { name: /Number of calls/ }), { target: { value: "3" } });
    fireEvent.click(within(dialog).getByRole("radio", { name: /1 hour/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    await heading("Approved", 2);
    const body = sent.find((r) => r.path.endsWith("/apr_call_subscribers/approve"))!.body as { calls: number; until: string };
    expect(body.calls).toBe(3);
    expect(new Date(body.until).getTime() - Date.now()).toBeGreaterThan(3_500_000);
    expect(new Date(body.until).getTime() - Date.now()).toBeLessThanOrEqual(3_600_000);
  });

  it("does not decline without a reason", async () => {
    const sent = open("apr_call_one");
    const dialog = await start("Decline…");
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    expect((await within(dialog).findAllByText("Enter a reason.")).length).toBeGreaterThan(0);
    expect(sent.some((r) => r.path.endsWith("/decline"))).toBe(false);
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Not this customer." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    await heading("Declined", 2);
    expect(screen.getByText("Not this customer.")).toBeInTheDocument();
  });

  it("says who decided first, and gives back what was written", async () => {
    open("apr_app_release", http.post(`${API}/approvals/:id/approve`, () => problem(409, "This request was already declined.", { decided_status: "denied", decided_by: "lisa.chang@example.com", decided_at: new Date().toISOString(), note: "Not yet." })));
    const dialog = await start("Approve…");
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Fine with me." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    expect((await screen.findByText(/already decided/)).closest("p")).toHaveTextContent("Your decision was not saved.");
    expect(screen.getByText("Fine with me.")).toBeInTheDocument();
    expect(screen.getByText("Not yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve…" })).toBeNull();
  });

  it("keeps the question open when the answer was not sent", async () => {
    open("apr_site_app", http.post(`${API}/approvals/:id/approve`, () => problem(500, "the database did not answer")));
    const dialog = await start("Approve…");
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Fine." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    expect(await within(dialog).findByText("The request could not be approved.")).toBeInTheDocument();
    expect(within(dialog).getByRole("textbox")).toHaveValue("Fine.");
  });

  it("warns against deciding when what changes did not load", async () => {
    open("apr_handler_paying", http.get(`${API}/scripts/:id/versions/:version`, () => problem(500, "no")));
    expect(await screen.findByText(/Review the details before you decide\./)).toBeInTheDocument();
  });

  it("can only be declined when there is nothing left to approve", async () => {
    open("apr_call_gone");
    expect(await screen.findByText("The connection has been deleted.")).toBeInTheDocument();
    expect(screen.getByText("The item no longer exists, so you can only decline this request.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve…" })).toBeNull();
    expect(screen.getAllByRole("button", { name: "Decline…" }).length).toBeGreaterThan(0);
  });

  it("says that a request is not for this reader", async () => {
    open("apr_nope");
    expect(await screen.findByText("Request not available")).toBeInTheDocument();
  });

  it("shows who asked that it waits, and for whom", async () => {
    localStorage.setItem("mock-persona", "analyst");
    signIn("sarah.chen@example.com", false);
    open("apr_public_benefits");
    expect(await heading("Waiting for a decision", 2)).toBeInTheDocument();
    expect(screen.getByText(/ask an administrator to decline it/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve…" })).toBeNull();
  });

  it("counts the automations of other people that need the file, and does not name them", async () => {
    open("apr_file_v6");
    expect(await screen.findByText("and 2 of other people")).toBeInTheDocument();
  });

  it("still opens the address of older emails", () => {
    expect(redirectFor("/approvals?request=apr_1")).toBe("/approvals/apr_1");
    expect(redirectFor("/approvals?q=x#all")).toBeNull();
  });
});
