import { screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { items } from "@/mocks/data/workStore";
import { endProjects, serveProjects } from "@/test/projects";
import { renderWithQuery, type SentRequest } from "@/test/serve";
import type { Settings } from "./contract";
import { work } from "./work";

// My work on Home (#3656): the reader's open work, the most urgent first.

const SETTINGS: Settings = { show: "week", project: "", n: 5, hide: false };
const go = vi.fn();
let sent: SentRequest[] = [];

function Home({ settings }: { settings: Settings }) {
  const read = work.useRead(settings, true);
  return read.data ? <><output>{work.count(read.data)}</output><work.Show data={read.data} settings={settings} onNavigate={go} /></> : null;
}

async function show(settings: Settings = {}) {
  sent = serveProjects();
  renderWithQuery(<Home settings={{ ...SETTINGS, ...settings }} />);
  await screen.findByRole("status");
  return screen.queryAllByRole("link");
}
const query = () => new URLSearchParams(sent.find((r) => r.path.includes("/work/list"))!.path.split("?")[1]);

afterEach(endProjects);

describe("My work on Home (#3656)", () => {
  it("lists what is overdue and due in the next 7 days, the oldest first, with its number and project", async () => {
    const rows = await show();
    expect(rows.map((r) => r.querySelector("bdi")!.textContent)).toEqual(["Ask for the figures of November", "Confirmation text opens the booking", "Fix the footer links", expect.any(String), "Collect the numbers of the stores"]);
    expect(within(rows[0]!).getByText("5 days late")).toHaveClass("text-destructive");
    expect(within(rows[0]!).getByText("Blocked: Finance closes the month on Friday")).toHaveClass("text-warn");
    expect(within(rows[2]!).getByText("Today").tagName).toBe("B");
    expect(rows[2]).toHaveTextContent(/[A-Z]+-\d+ · /);
    expect([query().getAll("f.person"), query().getAll("f.state"), query().getAll("f.due"), query().get("sort"), query().get("per_page")]).toEqual([["me"], ["backlog", "todo", "blocked"], ["late", "today", "7d"], "due", "5"]);
  });

  it("keeps what is overdue or due today, one project, and as many as are set", async () => {
    expect(await show({ show: "today" })).toHaveLength(3);
    endProjects();
    expect(await show({ project: "prj_report" })).toHaveLength(2);
    endProjects();
    expect(await show({ n: 3 })).toHaveLength(3);
  });

  it("puts open work without a due date last", async () => {
    const mine = items.find((x) => x.title === "Fix the footer links")!;
    mine.due = undefined;
    const rows = await show({ show: "all", n: 20 });
    expect(within(rows[rows.length - 1]!).getByText("No due date")).toBeInTheDocument();
    expect(query().has("f.due")).toBe(false);
  });

  it("says tomorrow, and a day without its year unless it is far away", async () => {
    vi.useFakeTimers({ now: new Date(2026, 11, 27, 12), toFake: ["Date"] });
    try {
      const mine = items.filter((x) => x.assignee === "sarah.chen@example.com" && x.state !== "closed" && !x.archived_at);
      // The others have dates counted from today, which may be one of these.
      const due = ["2026-12-28", "2027-01-02", "2027-11-02"];
      mine.forEach((x, i) => (x.due = due[i]));
      await show({ show: "all", n: 20 });
      for (const said of ["Tomorrow", "Jan 2", "Nov 2, 2027"]) expect(screen.getByText(said)).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("says what belongs in it when it is empty, and leads to My work of the Inbox", () => {
    const none = work.none as (s: Settings) => string;
    expect([none({ show: "today" }), none({ show: "week" }), none({ show: "all" })]).toEqual(["No work is overdue or due today.", "No work is due in the next 7 days.", "No open work is assigned to you."]);
    expect(work.link).toEqual({ label: "All my work", to: "/feedback#work" });
  });
});
