import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { entries, resetLogs, seedLogs } from "@/mocks/data/logStore";
import { LEE, ME } from "@/mocks/data/projectStore";
import { act, button, endProjects, pick, press, serveProjects, undo } from "@/test/projects";
import { renderAt } from "@/test/serve";
import { mondayOf } from "../projects/reports/reportAddress";
import { today } from "../projects/work/workWords";
import { WorkPage } from "./WorkPage";

// My entries, a tab of the Work page (#3712).

beforeEach(seedLogs);
afterEach(() => { endProjects(); localStorage.clear(); vi.unstubAllGlobals(); });

const open = (at: string, ...first: HttpHandler[]) => {
  const sent = serveProjects(...first);
  renderAt(at, (shown) => <WorkPage {...shown} />);
  return sent;
};
const region = (name: string | RegExp) => screen.findByRole("region", { name });
const address = () => window.location.search + window.location.hash;
const inWeek = (from: string, to: string) => entries.filter((e) => e.person === ME && e.day >= from && e.day <= to);

describe("My entries", () => {
  it("shows the week by day in every project, with what each logbook adds up to", async () => {
    open("/work#my-entries");
    const day = await region(/^Today /);
    expect(day).toHaveTextContent("2h 15m");
    expect(within(day).getByText("Text goes out with the right link now")).toBeInTheDocument();
    expect(within(day).getAllByText("by your assistant")).toHaveLength(1);
    // The person is the reader, so nobody is named.
    expect(within(day).queryByRole("columnheader", { name: "Person" })).toBeNull();
    const n = inWeek(mondayOf(), "9999").length;
    expect(await region("Totals of the week")).toHaveTextContent(new RegExp(`Time, ${n} entr`));
    expect(await button("Week after")).toBeDisabled();
    expect(screen.queryByRole("button", { name: "This week" })).toBeNull();
  });

  it("goes a week back and returns, and keeps the week in the address", async () => {
    const sent = open("/work#my-entries");
    await region(/^Today /);
    await press("Week before");
    await waitFor(() => expect(address()).toBe(`?week=${mondayOf(-1)}#my-entries`));
    await waitFor(() => expect(sent.some((r) => r.path.includes(`from=${mondayOf(-1)}`))).toBe(true));
    await press("This week");
    await waitFor(() => expect(address()).toBe("#my-entries"));
    await region(/^Today /);
  });

  it.each(["2999-01-01", "2026-13-45", "soon"])("reads a week of %s in a link as this one", async (week) => {
    open(`/work?week=${week}#my-entries`);
    await region(/^Today /);
    expect(await button("Week after")).toBeDisabled();
  });

  it("says so where nothing was recorded", async () => {
    entries.splice(0, entries.length);
    open("/work#my-entries");
    expect(await screen.findByText("No entries this week")).toBeInTheDocument();
    expect(screen.getByText("Entries you or your assistant record in any project appear here.")).toBeInTheDocument();
  });

  it("says who recorded one for the reader", async () => {
    entries.push({ ...entries[0]!, id: "ent_by", by: LEE, by_agent: false, note: "Added after the meeting" });
    open("/work#my-entries");
    const line = (await screen.findByText("Added after the meeting")).closest("td")!;
    expect(line).toHaveTextContent(/Recorded by /);
    expect(line).not.toHaveTextContent("by your assistant");
  });

  it("records one here, after asking what it is for", async () => {
    open("/work#my-entries");
    await region(/^Today /);
    await press("Add entry");
    const form = await screen.findByRole("dialog", { name: "Add entry" });
    expect(within(form).queryByRole("textbox", { name: /^Hours/ })).toBeNull();
    await pick(/^Work item, epic or project/, /^WEB-26/, "WEB-26");
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "20m" } });
    await pick(/^Activity/, "Support");
    await act("Save");
    await waitFor(() => expect(entries[entries.length - 1]).toMatchObject({ item: "kp_wi_26", person: ME, day: today(), values: { hours: 20 } }));
    await waitFor(async () => expect(await region(/^Today /)).toHaveTextContent("2h 35m"));
  });

  it("deletes one in place, and puts it back", async () => {
    open("/work#my-entries");
    const line = (await screen.findByText("Text goes out with the right link now")).closest("tr")!;
    fireEvent.click(within(line).getByRole("button", { name: "Delete this entry" }));
    await waitFor(async () => expect(await region(/^Today /)).toHaveTextContent("45m"));
    undo();
    await waitFor(async () => expect(await region(/^Today /)).toHaveTextContent("2h 15m"));
  });

  it("that could not be read says so", async () => {
    open("/work#my-entries", http.get("*/api/v1/portal/my-entries", () => HttpResponse.json({ detail: "down" }, { status: 500 })));
    expect(await screen.findByText("Your entries could not be loaded")).toBeInTheDocument();
  });
});

describe("the Work page", () => {
  it("has what is logged as a column where an item has some", async () => {
    open("/work#all-work");
    await screen.findByText("3h over");
    expect(document.querySelector('[data-column="logged"]')).not.toBeNull();
  });

  it("has nothing of the entries without a logbook, and still reports over the work", async () => {
    resetLogs();
    open("/work#all-work");
    await screen.findAllByRole("button", { name: /^More actions for/ });
    expect(screen.getAllByRole("tab").map((t) => t.textContent?.replace(/ \d+$/, ""))).toEqual(["My work", "Summary", "All work", "Reports"]);
    expect(screen.queryByRole("button", { name: "Add entry" })).toBeNull();
    expect(document.querySelector('[data-column="logged"]')).toBeNull();
    expect(screen.queryByText("Logged")).toBeNull();
  });
});
