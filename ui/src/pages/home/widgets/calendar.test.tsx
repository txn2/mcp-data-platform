import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { CalendarItem } from "@/api/portal/hooks/calendar";
import { userHandlers } from "@/mocks/handlers/users";
import { renderWithQuery, serve, type SentRequest } from "@/test/serve";
import { calendar } from "./calendar";
import type { Settings } from "./contract";

// The calendar of Home (#3657): the days, the words and the keys, for a day in
// two time zones.

const PROJECT = { id: "prj_h", name: "Harbor Street" };
const item = (day: string, name: string, more: Partial<CalendarItem> = {}): CalendarItem => ({ kind: "work", id: name, name, reference: "HAR-14", project: PROJECT, day, ...more });

const ITEMS = [
  item("2026-12-25", "Order the shelves"),
  item("2026-12-27", "Send the form", { reference: "HAR-22" }),
  item("2026-12-31", "December close", { kind: "epic", reference: "MEC-1" }),
  item("2026-12-31", "Hang the signs", { kind: "team", reference: "HAR-27", person: "olivia@example.com" }),
  item("2027-01-01", "Month-end export", { kind: "run", id: "au_1", reference: undefined, project: undefined, at: "2027-01-01T20:00:00Z" }),
];
const SETTINGS: Settings = { view: "month", kinds: ["work", "epic"], project: "", start: "mon" };

let sent: SentRequest[] = [];
const go = vi.fn();
const asked = () => sent.filter((r) => r.path.includes("/calendar?")).map((r) => new URLSearchParams(r.path.split("?")[1]));

/** Answers with the items of the days asked for. */
const answers = (items = ITEMS, more = {}) =>
  http.get("/api/v1/portal/calendar", ({ request }) => {
    const q = new URL(request.url).searchParams;
    const [from, to] = [q.get("from")!, q.get("to")!];
    return HttpResponse.json({ from, to, kinds: ["work", "team", "epic"], items: items.filter((x) => x.day <= to && (x.day >= from || q.has("late"))), ...more });
  });

function Home({ settings }: { settings: Settings }) {
  const read = calendar.useRead(settings, true);
  return read.data ? <><output>{calendar.count(read.data)}</output><calendar.Show data={read.data} settings={settings} onNavigate={go} /></> : null;
}

function show(settings: Settings = {}, ...handlers: Parameters<typeof serve>) {
  sent = serve(...(handlers.length ? handlers : [answers()]), ...userHandlers);
  return renderWithQuery(<Home settings={{ ...SETTINGS, ...settings }} />);
}

const day = (name: string | RegExp) => screen.findByRole("button", { name });
const heads = () => screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);

beforeEach(() => vi.useFakeTimers({ now: new Date("2026-12-27T18:00:00Z"), toFake: ["Date"] }));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllEnvs();
  go.mockReset();
});

describe("the calendar of Home (#3657)", () => {
  it("begins with today, reads the whole weeks of its month once, and says what each day holds", async () => {
    show();
    expect(await day("Today, Sunday, December 27, Send the form")).toHaveAttribute("aria-pressed", "true");
    expect(await day("Thursday, December 31, December close, Hang the signs")).toHaveAttribute("tabindex", "-1");
    expect(await day("Saturday, December 26, nothing")).toBeInTheDocument();
    expect(screen.getByText("December 2026")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Today" })).toBeNull();
    expect(asked()).toHaveLength(1);
    expect([asked()[0]!.get("from"), asked()[0]!.get("to"), asked()[0]!.getAll("kind")]).toEqual(["2026-11-30", "2027-01-03", ["work", "epic"]]);
    expect(screen.getByRole("status")).toHaveTextContent("5");
  });

  it.each([["month", "Thursday, December 31, One, Two, 2 more"], ["week", "Thursday, December 31, One, Two, Three, Four"]])("says the names that a day of a %s shows, and how many more there are", async (view, name) => {
    show({ view }, answers(["One", "Two", "Three", "Four"].map((n) => item("2026-12-31", n))));
    fireEvent.click(view === "week" ? await screen.findByRole("button", { name: "Next week" }) : await day(name));
    const words = (text: string) => text.replace(/\W+/g, " ").trim();
    expect(words(name)).toContain(words((await day(name)).textContent!));
  });

  it("lists the chosen day with its project, and opens an item", async () => {
    show();
    fireEvent.click(await day(/^Friday, December 25/));
    expect(heads()).toEqual(["Friday, December 25"]);
    const row = screen.getByRole("link", { name: /Order the shelves/ });
    expect(row).toHaveTextContent("HAR-14 · Harbor Street");
    expect(within(row).getByText("Late")).toHaveClass("text-destructive");
    fireEvent.click(row);
    expect(go).toHaveBeenCalledWith("/projects/prj_h/work/HAR-14");
    fireEvent.click(await day(/^Saturday, December 26/));
    expect(screen.getByText("Nothing on this day.")).toBeInTheDocument();
    fireEvent.click(await day(/^Friday, January 1/));
    expect(screen.getByRole("link", { name: /Month-end export/ })).toHaveTextContent(/Automation · \d+:00 [AP]M/);
    fireEvent.click(screen.getByRole("button", { name: "Today" }));
    expect(heads()).toEqual(["Today, Sunday, December 27"]);
  });

  it("goes by the arrow keys from day to day over the end of the month", async () => {
    show();
    fireEvent.click(await day(/^Thursday, December 31/));
    fireEvent.keyDown(await day(/^Thursday, December 31/), { key: "ArrowRight" });
    expect(await screen.findByText("January 2027")).toBeInTheDocument();
    const first = await day("Friday, January 1, Month-end export");
    expect(first).toHaveFocus();
    expect(first).toHaveAttribute("tabindex", "0");
    expect(screen.getAllByRole("button").filter((b) => b.dataset.day && b.tabIndex === 0)).toHaveLength(1);
    fireEvent.keyDown(first, { key: "ArrowUp" });
    expect(await day("Friday, December 25, Order the shelves")).toHaveFocus();
  });

  it("does not say that a day holds nothing before it is loaded, and says when it did not load", async () => {
    let free = () => {};
    const wait = new Promise<void>((done) => (free = done));
    let fails = true;
    show({}, http.get("/api/v1/portal/calendar", async ({ request }) => {
      if (!new URL(request.url).searchParams.get("from")!.startsWith("2027-02")) return undefined;
      await wait;
      return fails ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined;
    }), answers());
    await day(/^Today/);
    fireEvent.click(screen.getByRole("button", { name: "Next month" }));
    fireEvent.click(screen.getByRole("button", { name: "Next month" }));
    expect(await day("Monday, February 1, not loaded yet")).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByText("Nothing on this day.")).toBeNull();
    free();
    const again = await screen.findByRole("button", { name: /try again/i });
    fails = false;
    fireEvent.click(again);
    expect(await day("Monday, February 1, nothing")).toBeInTheDocument();
  });

  it("shows a week, from the day that is set", async () => {
    show({ view: "week", start: "sun", project: "prj_h" });
    expect(await screen.findByText("Dec 27 to Jan 2")).toBeInTheDocument();
    expect(asked()[0]!.get("project")).toBe("prj_h");
    fireEvent.click(screen.getByRole("button", { name: "Next week" }));
    expect(await screen.findByText("Jan 3 to Jan 9")).toBeInTheDocument();
    expect(heads()).toEqual(["Sunday, January 3"]);
  });

  it("lists the next 14 days: late work first, then the days that hold something", async () => {
    show({ view: "list" });
    await screen.findByText("Late", { selector: "h3" });
    expect(heads()).toEqual(["Late", "Today, Sunday, December 27", "Thursday, December 31", "Friday, January 1"]);
    expect([asked()[0]!.get("from"), asked()[0]!.get("to"), asked()[0]!.get("late")]).toEqual(["2026-12-27", "2027-01-09", "true"]);
    cleanup();
    show({ view: "list" }, answers([]));
    expect(await screen.findByText("Nothing in the next 14 days.")).toBeInTheDocument();
  });

  it("says that a project is no longer available", async () => {
    show({ project: "prj_gone" }, answers([], { project_gone: true }));
    expect(await screen.findByText("This project is no longer available.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("folds a day that holds many", async () => {
    show({}, answers(Array.from({ length: 16 }, (_, i) => item("2026-12-27", `Item ${i}`))));
    fireEvent.click(await screen.findByRole("button", { name: "Show 6 more" }));
    expect(screen.getAllByRole("link")).toHaveLength(16);
  });

  it("offers automation runs only to somebody with that section", () => {
    const data = { from: "", to: "", kinds: ["work" as const], items: [] };
    expect(calendar.offers!("kinds", "run", SETTINGS, data)).toBe(false);
    expect(calendar.offers!("kinds", "work", SETTINGS, data)).toBe(true);
    expect(calendar.offers!("view", "week", SETTINGS, data)).toBe(true);
  });
});

describe("today in another time zone", () => {
  // At the same moment it is the 27th in Los Angeles and the 28th in Auckland.
  it.each([["America/Los_Angeles", /^Today, Sunday, December 27, Send the form/], ["Pacific/Auckland", /^Today, Monday, December 28, nothing/]])("is the day it is in %s, and a due date stays on its day", async (zone, today) => {
    vi.stubEnv("TZ", zone);
    show();
    expect(await day(today)).toHaveAttribute("aria-pressed", "true");
    expect(await day(/Sunday, December 27, Send the form/)).toBeInTheDocument();
    await waitFor(() => expect(asked()[0]!.get("tz")).toBe(zone));
  });
});
