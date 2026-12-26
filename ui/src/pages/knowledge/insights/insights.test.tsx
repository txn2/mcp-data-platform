import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockInsight, mockInsights } from "@/mocks/data/insights";
import { insightHandlers } from "@/mocks/handlers/insights";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";

const PATH = "/api/v1/portal/knowledge/insights";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

const open = (address: string, ...first: HttpHandler[]) => openKnowledge(`/knowledge/insights${address}`, ...first, ...insightHandlers);

function asReader() {
  signIn("sarah.chen@example.com", false);
  localStorage.setItem("mock-persona", "analyst");
}

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const title = (name: string | RegExp) => screen.findByRole("heading", { level: 1, name });
const said = () => useToastState.getState().shown;
const menu = async (item: string | RegExp) => {
  fireEvent.keyDown(await button("More actions"), { key: "Enter" });
  return screen.findByRole("menuitem", { name: item });
};
const fill = (label: string | RegExp, value: string) => fireEvent.change(screen.getByRole("textbox", { name: label }), { target: { value } });

describe("the lists", () => {
  it("shows what waits, the longest first, and how long", async () => {
    const sent = open("?of=review");
    expect(await screen.findByText(/insights waiting\./)).toBeInTheDocument();
    expect(screen.getByText(/The oldest has been waiting for \d+ days, and \d+ for more than 30\./)).toBeInTheDocument();
    expect(sent.some((s) => s.path.startsWith(`${PATH}/list?of=review`))).toBe(true);
  });

  it("offers a person who does not review only their own", async () => {
    asReader();
    open("?of=review");
    expect(await screen.findByRole("link", { name: /Four in ten returns/ })).toBeInTheDocument();
    expect(screen.queryByText("To review")).toBeNull();
    expect(screen.queryByRole("checkbox", { name: /Select/ })).toBeNull();
    expect(screen.queryByRole("link", { name: "Changesets" })).toBeNull();
  });

  it("declines several for one reason, and takes that back", async () => {
    open("?of=review&q=online");
    const boxes = await screen.findAllByRole("checkbox", { name: /Online orders/ });
    boxes.slice(0, 2).forEach((b) => fireEvent.click(b));
    await press("Decline…");
    const dialog = await screen.findByRole("dialog", { name: "Decline 2 insights?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    expect(await within(dialog).findByText(/^Enter a reason\./)).toBeInTheDocument();
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "The number is 901 now." } });
    const before = mockInsights().filter((i) => i.status === "waiting").length;
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(said()?.text).toMatch(/^2 insights declined/));
    expect(mockInsights().filter((i) => i.status === "waiting")).toHaveLength(before - 2);
    said()!.undo!();
    await waitFor(() => expect(mockInsights().filter((i) => i.status === "waiting")).toHaveLength(before));
  });
});

describe("deciding", () => {
  it("approves by key, opens the next one, and undoes", async () => {
    const sent = open("/insight-1?of=review");
    await title(/^The column amount/);
    await screen.findByText(/^\d+ of \d+$/);
    fireEvent.keyDown(document.body, { key: "a" });
    await waitFor(() => expect(said()?.text).toMatch(/^Approved: “The column amount/));
    expect(sent.find((s) => s.path.endsWith("/decision"))?.body).toMatchObject({ decision: "approve" });
    await waitFor(() => expect(screen.queryByRole("heading", { level: 1, name: /^The column amount/ })).toBeNull());
    expect(window.location.pathname).not.toMatch(/insight-1$/);
    expect(window.location.search).toBe("?of=review");
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-1")!.status).toBe("waiting"));
  });

  it("goes back to the list after the last one", async () => {
    open("/insight-7?of=review&q=Four+in+ten");
    await title(/^Four in ten/);
    await press("Approve");
    await waitFor(() => expect(window.location.pathname).toBe("/knowledge/insights"));
    expect(said()?.text).toMatch(/Nothing else waits|^Approved/);
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-7")!.status).toBe("waiting"));
  });

  it("needs a reason to decline, and does not type the key into it", async () => {
    const sent = open("/insight-2?of=review");
    await title(/^Store 17/);
    expect(fireEvent.keyDown(document.body, { key: "d" })).toBe(false);
    const dialog = await screen.findByRole("dialog", { name: "Reason for declining" });
    fireEvent.keyDown(document.body, { key: "a" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    expect(sent.some((s) => s.path.endsWith("/decision"))).toBe(false);
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "It is open on Mondays since May." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(mockInsight("insight-2")!.status).toBe("declined"));
    expect(mockInsight("insight-2")!.decision!.note).toBe("It is open on Mondays since May.");
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-2")!.status).toBe("waiting"));
  });

  it("says that an approval was not saved, and tries again", async () => {
    let down = true;
    open("/insight-3?of=review", http.post(`${PATH}/:id/decision`, () => (down ? HttpResponse.json({ detail: "The server is busy." }, { status: 503 }) : undefined)));
    await press("Approve");
    expect(await screen.findByText(/Try again\./)).toHaveTextContent("Your decision could not be saved. The server is busy. Try again.");
    down = false;
    await press("Try again");
    await waitFor(() => expect(mockInsight("insight-3")!.status).toBe("approved"));
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-3")!.status).toBe("waiting"));
  });

  it("does not approve a text that was corrected meanwhile", async () => {
    open("/insight-3?of=review", http.post(`${PATH}/:id/decision`, () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "changed", changed_by: "x@example.com" }, { status: 409 })));
    await press("Approve");
    expect(await screen.findByText(/This insight was edited while you were viewing it\. The latest text is shown\./)).toBeInTheDocument();
    expect(mockInsight("insight-3")!.status).toBe("waiting");
  });

  it("does not name what replaces it where the reader may not open that", async () => {
    const outdated = mockInsights().find((i) => i.status === "outdated")!;
    open(`/${outdated.id}`, http.get(`/api/v1/portal/knowledge/insights/${outdated.id}`, () => HttpResponse.json({ ...outdated, replaced_by: { reference: "", kind: "", name: "" } })));
    expect(await screen.findByText(/You do not have access to its replacement\./)).toBeInTheDocument();
  });

  it("goes through them with J and K", async () => {
    open("/insight-1?of=review");
    await title(/^The column amount/);
    await screen.findByText(/^\d+ of \d+$/);
    fireEvent.keyDown(document.body, { key: "j" });
    await waitFor(() => expect(window.location.pathname).not.toMatch(/insight-1$/));
    await screen.findByText(/^\d+ of \d+$/);
    const next = window.location.pathname;
    await waitFor(() => {
      fireEvent.keyDown(document.body, { key: "k" });
      expect(window.location.pathname).not.toBe(next);
    });
  });
});

describe("what is said about one", () => {
  it("compares a number with the table as it is now", async () => {
    open("/insight-3?of=review");
    expect(await screen.findByText(/^Exists, with about 19,680 rows$/)).toBeInTheDocument();
  });

  it.each([
    ["insight-4", /That change was undone, so the insight needs a new decision\./],
    ["insight-5", /It was declined .+ and resubmitted/],
    ["insight-8", /^Change decision$/],
    ["insight-11", /It is available to everyone and to assistants\./],
    ["insight-13", /^No reason was given\.$/],
    ["insight-14", /It no longer appears in search\./],
  ])("%s says how it stands", async (id, text) => {
    open(`/${id}?of=everyone`);
    expect((await screen.findAllByText(text)).length).toBeGreaterThan(0);
  });

  it("keeps the rest when the tables and pages do not answer", async () => {
    const down = () => HttpResponse.json({ detail: "no" }, { status: 500 });
    open("/insight-1?of=review", http.get(`${PATH}/:id/tables`, down), http.get(`${PATH}/:id/pages`, down));
    await waitFor(() => expect(screen.getAllByRole("button", { name: "Try again" })).toHaveLength(2));
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
  });

  it("does not run what somebody wrote as HTML", async () => {
    open("/insight-1?of=review", http.get(`${PATH}/:id`, () => HttpResponse.json({ ...mockInsight("insight-1"), text: 'See <img src=x onerror="alert(1)"> and [here](javascript:alert(1)).', name_is_all: false })));
    await title(/^The column amount/);
    expect(document.querySelector("main img[onerror], img[src='x'], a[href^='javascript']")).toBeNull();
  });

  it("says who can help when it is not here", async () => {
    asReader();
    open("/insight-1");
    expect(await screen.findByText("This insight was withdrawn or belongs to someone else.")).toBeInTheDocument();
    await press("Go to your insights");
    expect(window.location.pathname).toBe("/knowledge/insights");
  });
});

describe("one's own", () => {
  it("is corrected and sent again after it was declined", async () => {
    asReader();
    const sent = open("/insight-12");
    await press("Edit and resubmit");
    const dialog = await screen.findByRole("dialog");
    fill(/^Insight/, "Visits of store 17 were counted twice until May.");
    fireEvent.click(within(dialog).getAllByRole("button").pop()!);
    await waitFor(() => expect(sent.find((s) => s.method === "PUT")?.body).toMatchObject({ text: "Visits of store 17 were counted twice until May." }));
    await waitFor(() => expect(mockInsight("insight-12")!.status).toBe("waiting"));
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-12")!.status).toBe("declined"));
  });

  it("is taken back, and that can be undone", async () => {
    asReader();
    open("/insight-7");
    fireEvent.click(await menu("Withdraw…"));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Withdraw" }));
    await waitFor(() => expect(mockInsight("insight-7")).toBeUndefined());
    await waitFor(() => expect(window.location.pathname).toBe("/knowledge/insights"));
    said()!.undo!();
    await waitFor(() => expect(mockInsight("insight-7")).toBeDefined());
  });

  it("says why one that another note replaced is not taken back", async () => {
    asReader();
    open("/insight-7", http.post(`${PATH}/:id/take-back`, () => HttpResponse.json({ detail: "It was replaced by another insight, so it cannot be withdrawn." }, { status: 409 })));
    fireEvent.click(await menu("Withdraw…"));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Withdraw" }));
    expect(await within(dialog).findByText(/The insight could not be withdrawn\. It was replaced by another insight, so it cannot be withdrawn\./)).toBeInTheDocument();
    expect(mockInsight("insight-7")).toBeDefined();
  });

  it("offers no decision to somebody who does not review", async () => {
    asReader();
    open("/insight-7");
    await title(/^Four in ten/);
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    fireEvent.keyDown(document.body, { key: "a" });
    expect(mockInsight("insight-7")!.status).toBe("waiting");
  });
});
