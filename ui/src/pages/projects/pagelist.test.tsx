import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { PageArrangement } from "@/api/portal/hooks/projectPages";
import type { ProjectItem, ProjectPage } from "@/api/portal/hooks/projects";
import { PageList } from "./PageList";
import { arrangeLinked, moved, snippet } from "./pageOrder";

// A project's page list (#3145): whole titles, linked pages A–Z or in a
// lead's order with one pinned for everyone, and Find a page over
// descriptions.

const at = "2026-12-17T00:00:00Z";
const own = (id: string, title: string, summary = ""): ProjectPage => ({ id, title, summary, updated_at: at, version: 1 });
const link = (id: string, name: string, description = ""): ProjectItem => ({ kind: "knowledge_page", id, name, facts: description ? { description } : {} });

const PAGES = [
  own("kp_brief", "Brief"),
  own("kp_hooks", "Stripe: webhooks setup for the billing service, test and live mode"),
  own("kp_refunds", "Stripe: refunds setup for support agents and the finance team", "Steps for support: when a chargeback arrives, refund before the dispute closes."),
  own("kp_payouts", "Stripe: payouts setup and the weekly reconciliation report"),
];
const LINKED = [
  link("kp_runbook", "Payments runbook"),
  link("kp_glossary", "Billing glossary"),
  link("kp_index", "Index of every Stripe page we keep"),
  link("kp_disputes", "Card disputes: what support says first", "Chargeback first reply and the evidence to gather."),
];

function list(props: Partial<Parameters<typeof PageList>[0]> = {}) {
  render(<PageList pages={PAGES} linked={LINKED} current="kp_brief" loading={false} onOpen={() => {}} {...props} />);
  return screen.getByRole("navigation", { name: "Project pages" });
}

/** linkedTitles is the linked pages as the list shows them, top to bottom. */
function linkedTitles(): string[] {
  const region = screen.getByRole("region", { name: "Linked pages" });
  return within(region)
    .getAllByRole("listitem")
    .map((li) => li.querySelector("button[aria-current], button:not([aria-label])")?.textContent ?? "");
}

function openMenu(name: string) {
  fireEvent.pointerDown(screen.getByRole("button", { name: `Arrange ${name}` }), { button: 0, ctrlKey: false, pointerType: "mouse" });
  return within(screen.getByRole("menu"));
}

describe("PageList (#3145)", () => {
  it("shows each whole title, with nothing cut, where titles share their first 30 characters", () => {
    const nav = list();
    for (const p of PAGES.slice(1)) {
      const b = within(nav).getByRole("button", { name: p.title });
      expect(b).toHaveTextContent(p.title);
      expect(b.className).not.toContain("truncate");
    }
  });

  it("lists linked pages A–Z when no order is set", () => {
    list();
    expect(linkedTitles()).toEqual(["Billing glossary", "Card disputes: what support says first", "Index of every Stripe page we keep", "Payments runbook"]);
    expect(screen.queryByRole("combobox", { name: "Order" })).toBeNull();
  });

  it("puts the pinned page first, then a lead's order, for a reader who is not a lead", () => {
    list({ arrangement: { order: ["kp_runbook", "kp_disputes"], pinned: "kp_index" } });
    expect(linkedTitles()).toEqual(["Index of every Stripe page we keep", "Payments runbook", "Card disputes: what support says first", "Billing glossary"]);
    expect(screen.getByLabelText("Pinned")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Arrange / })).toBeNull();
  });

  it("gives a lead the order control and a menu that pins, moves and unlinks", () => {
    const onArrange = vi.fn<(a: PageArrangement) => void>();
    const onUnlink = vi.fn<(id: string) => void>();
    const arranging = { arrangement: { order: [], pinned: "" }, onArrange, onUnlink };
    list({ arranging });

    fireEvent.change(screen.getByRole("combobox", { name: "Order" }), { target: { value: "set" } });
    expect(onArrange).toHaveBeenLastCalledWith({ order: ["kp_glossary", "kp_disputes", "kp_index", "kp_runbook"], pinned: "" });

    let menu = openMenu("Index of every Stripe page we keep");
    fireEvent.click(menu.getByRole("menuitem", { name: "Pin to the top" }));
    expect(onArrange).toHaveBeenLastCalledWith({ order: [], pinned: "kp_index" });

    menu = openMenu("Card disputes: what support says first");
    fireEvent.click(menu.getByRole("menuitem", { name: "Move up" }));
    expect(onArrange).toHaveBeenLastCalledWith({ order: ["kp_disputes", "kp_glossary", "kp_index", "kp_runbook"], pinned: "" });

    menu = openMenu("Billing glossary");
    expect(menu.getByRole("menuitem", { name: "Move up" })).toHaveAttribute("data-disabled");
    fireEvent.click(menu.getByRole("menuitem", { name: "Unlink" }));
    expect(onUnlink).toHaveBeenCalledWith("kp_glossary");
  });

  it("finds a page by a word only its description holds, and shows the words matched", () => {
    list();
    fireEvent.change(screen.getByRole("searchbox", { name: "Find a page" }), { target: { value: "chargeback" } });
    const matches = screen.getAllByTestId("description-match");
    expect(matches).toHaveLength(2);
    expect(matches[0]).toHaveTextContent("when a chargeback arrives, refund before…");
    expect(within(matches[0] as HTMLElement).getByText("chargeback").tagName).toBe("MARK");
    expect(linkedTitles()[0]).toContain("Card disputes: what support says first");
  });

  it("says where it looked when nothing matches", () => {
    list();
    fireEvent.change(screen.getByRole("searchbox", { name: "Find a page" }), { target: { value: "zzz" } });
    expect(screen.getByText("No page matches the search. It looks in titles and descriptions.")).toBeInTheDocument();
  });
});

describe("pageOrder", () => {
  it("keeps the pinned page first and a moved page within the list", () => {
    const order = arrangeLinked(LINKED, { order: [], pinned: "kp_runbook" });
    expect(order.map((it) => it.id)).toEqual(["kp_runbook", "kp_glossary", "kp_disputes", "kp_index"]);
    expect(moved(order, "kp_runbook", "kp_glossary", -1)).toEqual(["kp_glossary", "kp_disputes", "kp_index"]);
    expect(moved(order, "kp_runbook", "kp_index", 1)).toEqual(["kp_glossary", "kp_disputes", "kp_index"]);
    expect(moved(order, "kp_runbook", "kp_glossary", 1)).toEqual(["kp_disputes", "kp_glossary", "kp_index"]);
  });

  it("cuts a long description to the words around the match", () => {
    expect(snippet("a b c d e f MATCH g h i j k", "match")).toEqual({ before: "…d e f ", match: "MATCH", after: " g h i…" });
    expect(snippet("match here", "match")).toEqual({ before: "", match: "match", after: " here" });
    expect(snippet("nothing", "match")).toBeNull();
    expect(snippet("anything", "")).toBeNull();
  });
});
