import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import type { WebhookStatusOverview } from "@/api/admin/types";
import { findMockWebhook } from "@/mocks/data/webhookStore";
import { chooseIn, press, said, sentTo, undo } from "@/test/doing";
import { partPath, readPlace, refusedOf, requestsOf } from "./list/address";
import { orNone, perStep, sumBy, sumsOf } from "./list/counts";
import { ADMIN, open, startWithMocks } from "./testWebhooks";
import { WebhookRoutes } from "./WebhookRoutes";

startWithMocks();

it("draws nothing at an address that has no page, which the frame says", () => {
  const path = "/admin/webhooks/orders/more";
  const { container } = render(<WebhookRoutes route={path} currentPath={path} onNavigate={() => undefined} />);
  expect(container).toBeEmptyDOMElement();
});

const LIST = `${ADMIN}/webhooks/list`;
const rowOf = async (name: string) => (await screen.findByRole("link", { name })).closest("tr, li") as HTMLElement;

describe("the list of sources", () => {
  it("says first what is wrong, with the reason and what happens next", async () => {
    open("");
    await press("Show");
    const card = (await screen.findByRole("heading", { name: /sources need attention$/ })).closest("[data-slot=card]") as HTMLElement;
    expect(within(card).getByText(/could not be created yet\. No events are lost/)).toBeInTheDocument();
    fireEvent.click(within(card).getByRole("button", { name: "Show error of supplier-prices" }));
    expect(within(card).getByText(/connection refused/)).toBeInTheDocument();
  });

  it("leads from a source that refuses everything to what it refused", async () => {
    open("");
    await press("Show");
    await press(/^Show all /);
    await press("View the rejected requests of stock-counts");
    expect(await screen.findByRole("tab", { name: "Rejected", selected: true })).toBeInTheDocument();
    expect(window.location.search).toContain("f.source=stock-counts");
  });

  it("asks before one was turned off, and turns it on again with Undo", async () => {
    const sent = open("?q=supplier-prices");
    await rowOf("supplier-prices");
    await chooseIn("Actions for supplier-prices", "Turn off…");
    expect(await screen.findByText("The automation “Supplier price changes” no longer starts with its events.")).toBeInTheDocument();
    await press("Turn off");
    await waitFor(() => expect(said()).toBe("supplier-prices was turned off"));
    undo();
    await waitFor(() => expect(sentTo(sent, "PUT", /enabled$/).map((s) => s.body)).toEqual([{ enabled: false }, { enabled: true }]));
  });

  it("says why one cannot be turned on", async () => {
    open("?q=team-inbox");
    await rowOf("team-inbox");
    fireEvent.keyDown(screen.getByRole("button", { name: "Actions for team-inbox" }), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: /^Turn on/ })).toHaveTextContent("The password has not been entered.");
  });

  it("sets after how long people are told, and takes it back", async () => {
    const sent = open("?q=billing");
    await rowOf("billing-events");
    await chooseIn("Actions for billing-events", "Inactivity alert…");
    fireEvent.click(await screen.findByRole("radio", { name: /^Off/ }));
    await press("Save");
    await waitFor(() => expect(said()).toBe("Inactivity alerts for billing-events are turned off"));
    undo();
    await waitFor(() => expect(sentTo(sent, "PUT", /silence$/).map((s) => s.body)).toEqual([{ minutes: 0 }, { minutes: 1440 }]));
  });

  it.each([404, 503])("says what is missing where webhooks cannot work: %i", async (status) => {
    open("", http.get(LIST, () => HttpResponse.json({ detail: "no" }, { status })));
    expect(await screen.findByText("Webhooks are not set up")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add source" })).toBeNull();
  });

  it("can be tried again after another failure", async () => {
    open("", http.get(LIST, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.queryByText("Webhooks are not set up")).toBeNull();
  });
});

describe("the other parts of Webhooks", () => {
  it("shows why requests were refused, and opens one of the reasons", async () => {
    open("?tab=requests&source=new-orders&at=7d");
    expect(await screen.findByRole("heading", { name: /^Received events/ })).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("link", { name: /^Too large/ }));
    await waitFor(() => expect(window.location.search).toMatch(/tab=refused.*f\.source=new-orders.*f\.outcome=too_large/));
  });

  it("shows one refusal with what to do, and what a sender wrote only as text", async () => {
    const evil = "<img src=x onerror=alert(1)>";
    open("?tab=refused", http.get(`${ADMIN}/webhooks/refused`, () => HttpResponse.json({
      items: [{ id: "r1", source: "new-orders", outcome: "invalid_body", reason: evil, count: 2, at: "2026-12-24T09:00:00Z", first_at: "2026-12-24T08:59:00Z", event_ids: [evil] }],
      total: 1, all: 1, page: 1, per_page: 25, filters: {}, totals: {}, kept: 50,
    })));
    const link = await screen.findByRole("link", { name: /JSON/ });
    fireEvent.click(link);
    expect(await screen.findByText("Solution:")).toBeInTheDocument();
    expect(screen.getAllByText(evil).length).toBeGreaterThan(0);
    expect(document.querySelector("img[src='x']")).toBeNull();
  });

  it.each([
    [12, /12 events on its disk are saved when it starts again/],
    [0, /No events are waiting on its disk/],
  ])("says what happens to the %i events of a server that stopped", async (events, says) => {
    open("?tab=servers", http.get(`${ADMIN}/webhooks/status`, async () => {
      const spool = { replica: "portal-1", reporting: false, events, bytes: 900, max_bytes: 1000, max_age_seconds: 3600, drain_failures: 0, drained_events: 5, started_at: "2026-12-24T08:00:00Z", updated_at: "2026-12-24T08:59:00Z" };
      const empty: Partial<WebhookStatusOverview["history"]> = { replicas: [], ack: [], compactions: [], storage: [], sizing: { warn_at_percent: 50 } as WebhookStatusOverview["history"]["sizing"] };
      return HttpResponse.json({ range: "day", from: "2026-12-23T09:00:00Z", to: "2026-12-24T09:00:00Z", sources: [], volume: [], spools: [spool], history: empty });
    }));
    expect(await screen.findByText("This server has stopped.")).toBeInTheDocument();
    expect(screen.getByText(says)).toBeInTheDocument();
  });
});

describe("the address of a part", () => {
  it("keeps the source and the time when the part changes", () => {
    const place = readPlace("/admin/webhooks?tab=requests&at=7d&source=shop");
    expect(place).toEqual({ part: "requests", range: { key: "7d" }, source: "shop" });
    expect(partPath({ ...place, part: "refused" })).toBe("/admin/webhooks?tab=refused&f.at=7d&f.source=shop");
    expect(readPlace(partPath({ ...place, part: "refused" }))).toMatchObject({ part: "refused", source: "shop", range: { key: "7d" } });
    expect(partPath({ part: "sources", range: { key: "24h" }, source: "" })).toBe("/admin/webhooks");
    expect(requestsOf("a b")).toBe("/admin/webhooks?tab=requests&source=a+b");
    expect(refusedOf("shop", undefined, "too_large")).toBe("/admin/webhooks?tab=refused&f.source=shop&f.outcome=too_large");
  });

  it("does not know a part that somebody typed", () => {
    expect(readPlace("/admin/webhooks?tab=toString").part).toBe("sources");
    expect(readPlace("/admin/webhooks?tab=refused&f.source=a&f.source=b").source).toBe("");
  });
});

describe("the counts", () => {
  const point = (outcome: string, count: number, at = "2026-12-24T08:00:00Z") => ({ at, source: "shop", outcome, count }) as WebhookStatusOverview["volume"][number];

  it("adds up what became of the requests", () => {
    expect(sumsOf([point("accepted", 5), point("accepted", 2), point("unauthorized", 3), point("write_failed", 1)])).toMatchObject({ accepted: 7, refused: 3, lost: 1 });
    expect(sumBy([point("a", 1), point("b", 5), point("a", 2)], (p) => p.outcome, (p) => p.count).map((r) => [r.key, r.value])).toEqual([["b", 5], ["a", 3]]);
  });

  it("puts each number into its step, and nothing where there was none", () => {
    const FIVE = 5 * 60_000;
    const starts = [0, FIVE, 2 * FIVE];
    const at = (ms: number) => new Date(ms).toISOString();
    const values = perStep([{ at: at(1), n: 2 }, { at: at(FIVE - 1), n: 3 }, { at: at(2.5 * FIVE), n: 4 }], starts, "five", (p) => p.n, (a, b) => a + b);
    expect(values).toEqual([5, null, 4]);
    expect(orNone(values)).toEqual([5, 0, 4]);
  });
});

it("knows the mock sources that these tests name", () => {
  expect(["stock-counts", "supplier-prices", "billing-events", "team-inbox"].every((n) => findMockWebhook(n))).toBe(true);
});
