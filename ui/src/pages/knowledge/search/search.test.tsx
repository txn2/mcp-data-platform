import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Found, FoundAnswer } from "@/api/portal/hooks/knowledgeSearch";
import { hushToast } from "@/lib/toast";
import { knowledgeSearchHandlers } from "@/mocks/handlers/knowledgeSearch";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { askedPath, readAsked } from "./address";

const SEARCH = "/api/v1/portal/search";

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  localStorage.clear();
});
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
});

const open = (address = "", ...first: HttpHandler[]) => openKnowledge(`/knowledge${address}`, ...first, ...knowledgeSearchHandlers);
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const box = () => screen.findByRole("searchbox", { name: "Search everything that is known" });
const reader = () => useAuthStore.setState({ user: { user_id: "d", email: "d@example.com", roles: [], is_admin: false, portal: { knowledge: "read" } } });

const one = (kind: Found["kind"], id: string, more: Partial<Found> = {}): Found => ({ kind, id, name: `Name ${id}`, text: "", tables: [], words: [], matched: [], ...more });
const answer = (items: Found[], more: Partial<FoundAnswer> = {}) => http.get(`${SEARCH}/results`, () => HttpResponse.json({ items, kinds: [...new Set(items.map((i) => i.kind))].map((kind) => ({ kind, matched: items.filter((i) => i.kind === kind).length, more: false, hidden: 0, failed: false })), hidden: 0, words_only: false, ...more }));
const none = (kinds: Partial<FoundAnswer["kinds"][number]>[]) => answer([], { kinds: kinds.map((k) => ({ kind: "page", matched: 0, more: false, hidden: 0, failed: false, ...k })) });

describe("the address of a search", () => {
  it("reads back what it wrote, and leaves out a kind it does not know", () => {
    const asked = { words: "gift card", kinds: ["page" as const, "table" as const], terms: ["a.b=c"], by: "kind" as const };
    expect(readAsked(askedPath(asked))).toEqual(asked);
    expect(readAsked("/knowledge?kind=page&kind=nothing&kind=page")).toEqual({ words: "", kinds: ["page"], terms: [], by: "best" });
    expect(askedPath({ words: "" })).toBe("/knowledge");
  });
});

describe("before anything is typed", () => {
  it("shows what can be searched, and starts in one kind", async () => {
    open();
    await press("Search only in Knowledge pages");
    await waitFor(() => expect(readAsked(window.location.search).kinds).toEqual(["page"]));
    expect(await screen.findByText(/^Searches only in Knowledge pages/)).toBeInTheDocument();
  });

  it("offers what was searched lately, and forgets it", async () => {
    open("?q=returns");
    await screen.findByRole("region", { name: "Results" });
    cleanup();
    open();
    const lately = await screen.findByRole("region", { name: "Searched lately" });
    fireEvent.click(within(lately).getByRole("button", { name: "returns" }));
    expect(await screen.findByRole("region", { name: "Results" })).toBeInTheDocument();
    cleanup();
    open();
    await press("Forget these");
    expect(screen.queryByRole("region", { name: "Searched lately" })).toBeNull();
  });

  it("offers the first page where nothing is written, only to those who write", async () => {
    const empty = http.get(`${SEARCH}/kinds`, () => HttpResponse.json({ kinds: [{ kind: "page", count: 0 }, { kind: "call" }] }));
    open("", empty);
    expect(await screen.findByRole("button", { name: "Write the first page" })).toBeInTheDocument();
    cleanup();
    reader();
    open("", empty);
    expect(await screen.findByText("Nothing is written down yet")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Write the first page" })).toBeNull();
  });

  it("still searches when it cannot say what there is", async () => {
    open("", http.get(`${SEARCH}/kinds`, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The search itself still works.")).toBeInTheDocument();
    expect(await box()).toBeEnabled();
  });
});

describe("searching", () => {
  it("starts from two letters on, and at once with Enter", async () => {
    const sent = open();
    fireEvent.change(await box(), { target: { value: "r" } });
    expect(screen.getByRole("status")).toHaveTextContent("Type one more letter to start searching.");
    fireEvent.change(await box(), { target: { value: "returns" } });
    fireEvent.keyDown(await box(), { key: "Enter" });
    const results = await screen.findByRole("region", { name: "Results" });
    expect(within(results).getByRole("link", { name: "Returns without a receipt" })).toHaveAttribute("href", expect.stringContaining("/knowledge/pages/returns"));
    expect(sent.filter((r) => r.path.includes("/results"))).toHaveLength(1);
  });

  it("shows ten and then more, and says when it is only the best fifty", async () => {
    open("?q=many", answer(Array.from({ length: 50 }, (_, i) => one("page", `p${i}`))));
    await screen.findByText("The 50 best");
    expect(screen.getAllByRole("listitem")).toHaveLength(10);
    for (let i = 0; i < 4; i += 1) await press("Show 10 more");
    expect(screen.getAllByRole("listitem")).toHaveLength(50);
    expect(screen.getByText(/These are the 50 best/)).toBeInTheDocument();
  });

  it("puts one kind under the other", async () => {
    open("?q=many&by=kind", answer([...Array.from({ length: 6 }, (_, i) => one("table", `t${i}`)), one("page", "p")]));
    const tables = await screen.findByRole("region", { name: "Tables 6" });
    expect(within(tables).getAllByRole("listitem")).toHaveLength(4);
    fireEvent.click(within(tables).getByRole("button", { name: "Show all 6" }));
    expect(within(tables).getAllByRole("listitem")).toHaveLength(6);
    await press("Best first");
    expect(await screen.findByRole("region", { name: "Results" })).toBeInTheDocument();
  });

  it("says what a result without a page is", async () => {
    open("?q=refunds");
    await press("List all refunds");
    const sheet = await screen.findByRole("dialog", { name: "List all refunds" });
    expect(sheet).toHaveTextContent("An operation of Stripe");
    expect(sheet).toHaveTextContent("Use “List all refunds” in Stripe for me");
  });

  it("marks the pieces the search was in, and says how it was found otherwise", async () => {
    open("?q=returns", answer([one("page", "a", { text: "It was Returned late.", words: ["Returned"] }), one("page", "b", { matched: ["Region: North"] })]));
    expect((await screen.findByText("Returned")).tagName).toBe("MARK");
    expect(screen.getByText("Region: North")).toBeInTheDocument();
  });

  it("shows text written by others as text", async () => {
    open("?q=else", answer([one("page", "p", { name: "<img src=x onerror=alert(1)>", text: "<script>bad()</script>" })]));
    expect(await screen.findByText("<script>bad()</script>")).toBeInTheDocument();
    expect(document.querySelector("main img, li img, li script")).toBeNull();
  });

  it("says that only words were compared, how much is hidden, and what was not searched", async () => {
    open("?q=meaning%20sales");
    expect(await screen.findByText(/Only the words were compared/)).toBeInTheDocument();
    expect(await screen.findByText(/results are hidden because you do not have access/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Change it in Personas" })).toBeInTheDocument();
    cleanup();
    open("?q=x1", answer([one("page", "p")], { kinds: [{ kind: "page", matched: 1, more: false, hidden: 0, failed: false }, { kind: "asset", matched: 0, more: false, hidden: 0, failed: true }] }));
    expect(await screen.findByText("Some kinds could not be searched.")).toBeInTheDocument();
    expect(screen.getByText(/Assets are missing here/)).toBeInTheDocument();
  });
});

describe("nothing found", () => {
  it("offers to write a page only when nobody wrote about it", async () => {
    open("?q=zebra");
    expect(await screen.findByText("Nothing you may open fits “zebra”")).toBeInTheDocument();
    await press("Write a page about it");
    await waitFor(() => expect(window.location.pathname + window.location.search).toContain("/knowledge/new?title=zebra"));
    cleanup();
    reader();
    open("?q=zebra");
    await screen.findByText("Nothing you may open fits “zebra”");
    expect(screen.queryByRole("button", { name: "Write a page about it" })).toBeNull();
  });

  it("shows the other kinds when the chosen one has nothing", async () => {
    open("?q=returns&kind=prompt", none([{ kind: "prompt" }, { kind: "page", matched: 1 }]));
    expect(await screen.findByText("Nothing of this kind fits “returns”")).toBeInTheDocument();
    expect(screen.getByText("There is 1 result of other kinds.")).toBeInTheDocument();
    await press("Show all kinds");
    await waitFor(() => expect(readAsked(window.location.search).kinds).toEqual([]));
  });

  it("does not say that nothing exists when a kind did not answer, or is closed to the reader", async () => {
    open("?q=returns", none([{ failed: true }]));
    expect(await screen.findByText(/nobody knows whether something there fits/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Write a page about it" })).toBeNull();
    cleanup();
    reader();
    open("?q=returns", none([{ kind: "table", hidden: 1 }]));
    expect(await screen.findByText("You do not have access to the matching results")).toBeInTheDocument();
    expect(screen.getByText(/An administrator can change that/)).toBeInTheDocument();
  });

  it("searches without the attributes", async () => {
    open("?q=returns&attr=billing.code%3D1", none([{}]));
    await press("Search without the attributes");
    await waitFor(() => expect(readAsked(window.location.search)).toMatchObject({ words: "returns", terms: [] }));
  });

  it("keeps the words when the search is down", async () => {
    open("?q=returns", http.get(`${SEARCH}/results`, () => HttpResponse.json({ detail: "no" }, { status: 503 })));
    expect(await screen.findByText("The search does not work just now")).toBeInTheDocument();
    expect(await box()).toHaveValue("returns");
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});
