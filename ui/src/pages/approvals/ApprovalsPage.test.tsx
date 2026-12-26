import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { ApprovalsPage } from "./ApprovalsPage";
import { nearWords, sayTimeLeft } from "./words";

const API = "/api/v1/portal";
const address = () => window.location.pathname + window.location.search + window.location.hash;

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  act(() => hushToast());
  localStorage.removeItem("mock-persona");
  vi.unstubAllGlobals();
});

function open(path: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...approvalHandlers, ...sharedHandlers);
  renderAt(path, (at) => <><ApprovalsPage {...at} /><Toasts /></>);
  return sent;
}
const row = async (name: RegExp) => (await screen.findAllByRole("link", { name }))[0]!.closest("[role=row], li, tr") as HTMLElement;
const lists = (sent: { path: string }[]) => sent.filter((r) => r.path.includes("/approvals/list")).map((r) => r.path);

describe("Approvals (#3331)", () => {
  it("starts with what waits for the reader, the one that ends first on top", async () => {
    open("/approvals");
    expect(await screen.findByRole("tab", { name: /To decide\s*19/, selected: true })).toBeInTheDocument();
    const links = screen.getAllByRole("link", { name: /“|version/ });
    expect(links[0]).toHaveTextContent("Put release 41 of “marketing” on production");
    expect(links[0]).toHaveAttribute("href", expect.stringMatching(/\/approvals\/apr_release_store$/));
  });

  it("sorts by what is asked", async () => {
    const sent = open("/approvals?sort=name");
    const [first, second] = await screen.findAllByRole("link", { name: /“|version/ });
    expect(first!.textContent!.localeCompare(second!.textContent!)).toBeLessThanOrEqual(0);
    expect(lists(sent)[0]).toContain("sort=name");
  });

  it("keeps the search in another tab, and holds back a filter that means nothing there", async () => {
    const sent = open("/approvals?q=marketing&f.status=approved#all");
    await screen.findByRole("tab", { name: /Everyone’s/, selected: true });
    fireEvent.mouseDown(screen.getByRole("tab", { name: /To decide/ }), { button: 0 });
    expect(await screen.findByText(/Still set, but not used in this tab: Status/)).toHaveTextContent("Approved");
    expect(address()).toBe("/approvals?q=marketing&f.status=approved");
    const last = lists(sent)[lists(sent).length - 1]!;
    expect(last).toContain("part=decide");
    expect(last).toContain("q=marketing");
    expect(last).not.toContain("f.status");
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(address()).toBe("/approvals?q=marketing"));
  });

  it("says where else the same words find something", async () => {
    open("/approvals?q=createLead");
    const found = await screen.findByRole("button", { name: /1 request in “I asked”/ });
    fireEvent.click(found);
    expect(await screen.findByRole("link", { name: /createLead/ })).toBeInTheDocument();
    expect(address()).toBe("/approvals?q=createLead#asked");
  });

  it("asks before a request is withdrawn, and shows it as withdrawn", async () => {
    const mine = { id: "apr_x", type: "plan", asks: "Let “weekly” make 2 calls", status: "pending", requested_by: "sarah.chen@example.com", created_at: new Date().toISOString(), can_decide: false, can_withdraw: true };
    let gone = false;
    const part = { all: 1, total: 1 };
    const sent = open("/approvals#asked",
      http.get(`${API}/approvals/list`, () => HttpResponse.json({ items: [{ ...mine, ...(gone && { status: "withdrawn", can_withdraw: false }) }], total: 1, all: 1, page: 1, per_page: 50, filters: {}, types: [], parts: { decide: part, asked: part, all: part } })),
      http.post(`${API}/approvals/apr_x/withdraw`, () => { gone = true; return HttpResponse.json({ ...mine, status: "withdrawn", request: {}, facts: { now: {}, done: false }, words: { approve: [], decline: "" }, queue: { position: 0, total: 0 } }); }));
    const one = await row(/weekly/);
    fireEvent.pointerDown(within(one).getByRole("button", { name: /weekly|More/ }), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Withdraw…" }));
    const ask = await screen.findByRole("alertdialog").catch(() => screen.getByRole("dialog"));
    expect(ask).toHaveTextContent("Withdraw this request?");
    expect(sent.some((r) => r.path.endsWith("/withdraw"))).toBe(false);
    fireEvent.click(within(ask).getByRole("button", { name: "Withdraw it" }));
    expect(await screen.findByText("The request is withdrawn")).toBeInTheDocument();
    expect(await within(await row(/weekly/)).findByText("Withdrawn")).toBeInTheDocument();
  });

  it("shows one list, without tabs, to somebody who is never asked to decide", async () => {
    signIn("sarah.chen@example.com", false);
    const none = { all: 0, total: 0 };
    open("/approvals", http.get(`${API}/approvals/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, page: 1, per_page: 50, filters: {}, types: [], parts: { decide: none, asked: none, all: none } })));
    expect(await screen.findByText("You have not asked for anything")).toBeInTheDocument();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("shows what was decided lately when nothing waits", async () => {
    const real = { all: 0, total: 0 };
    open("/approvals", http.get(`${API}/approvals/list`, ({ request }) => (new URL(request.url).searchParams.get("part") === "decide"
      ? HttpResponse.json({ items: [], total: 0, all: 0, page: 1, per_page: 50, filters: {}, types: [], parts: { decide: real, asked: real, all: { all: 9, total: 9 } } })
      : undefined)));
    expect(await screen.findByText("Nothing waits for your decision")).toBeInTheDocument();
    const lately = await screen.findByRole("region", { name: "Decided in the last 7 days" });
    expect(within(lately).getAllByRole("listitem").length).toBeGreaterThan(0);
    fireEvent.click(within(lately).getByRole("button", { name: "Show everyone’s requests" }));
    expect(address()).toBe("/approvals#all");
  });
});

describe("words", () => {
  it("shows the part of a reason that was found", () => {
    const text = `${"The stores open on Saturday and the letters go out before that. ".repeat(2)}The supplier sent new prices.`;
    expect(nearWords(text, "supplier")).toMatch(/^….*supplier sent new prices\.$/);
    expect(nearWords("Short supplier text", "supplier")).toBe("Short supplier text");
  });
  it("never says that a request ended in the future", () => {
    expect(sayTimeLeft(new Date(Date.now() - 1000).toISOString())).toBe("now");
  });
});
