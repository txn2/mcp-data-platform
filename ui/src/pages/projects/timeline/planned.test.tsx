import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import type { PlannedLine, TimelinePlanned } from "@/api/portal/hooks/projectTimeline";
import { toAddress } from "@/lib/list";
import { askOf, readLook } from "@/pages/work/address";
import { at, endProjects, press, serveProjects, showProjects } from "@/test/projects";

// What is planned, over what happened (#3594).

const WEB = "/projects/prj_web";
const day = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`; };
const line = (more: Partial<PlannedLine>): PlannedLine => ({ id: "w1", kind: "work_item", reference: "WEB-1", title: "Order the tills", path: "/portal/projects/prj_web/work/WEB-1", state: "todo", late: false, project: "prj_web", project_name: "Northwind website", ...more });
const planning = (more: Partial<TimelinePlanned>) => http.get("*/api/v1/portal/projects/:id/timeline/planned", () => HttpResponse.json({ lines: [], dates: [], undated: 0, ...more }));

afterEach(endProjects);

describe("what is coming up", () => {
  it("counts the open work that has no dates, and its link lists exactly that work", async () => {
    serveProjects();
    showProjects(`${WEB}/timeline?view=log`);
    const coming = await screen.findByRole("region", { name: "Coming up" });
    const link = within(coming).getByRole("link", { name: /open work items?$/ });
    const n = Number(link.textContent!.split(" ")[0]);
    expect(n).toBeGreaterThan(0);
    fireEvent.click(link);
    await waitFor(() => expect(at()).toBe(`${WEB}/work?view=list&due=undated`));
    expect(await screen.findByRole("button", { name: /No dates/ })).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole("button", { name: /^Status of / })).toHaveLength(n));
  });

  it("counts that work of the sub-projects too, and leads to the list that has it", async () => {
    const sent = serveProjects();
    showProjects("/projects/prj_acme/timeline?view=log");
    const link = within(await screen.findByRole("region", { name: "Coming up" })).getByRole("link", { name: /open work items?$/ });
    fireEvent.click(link);
    await waitFor(() => expect(at()).toBe("/work?group=project&f.project=prj_web&f.due=undated"));
    expect(window.location.hash).toBe("#all-work");
    const { state } = askOf(readLook(at() + window.location.hash));
    const list = await (await fetch(`/api/v1/portal/work/list${toAddress(state)}`)).json();
    expect(`${list.total} open work items`).toBe(link.textContent);
    expect(sent.some((r) => r.path.includes("include_sub_projects=true"))).toBe(true);
  });

  it("is each day ahead on which something starts, is due or ends, the soonest first, and nothing closed", async () => {
    serveProjects(planning({
      lines: [line({ start: day(-3), due: day(6), assignee: "sarah.chen@example.com" }), line({ id: "w2", title: "Lamps", due: day(-1), late: true }), line({ id: "w3", title: "Old lamps", start: day(1), due: day(2), state: "closed" })],
      dates: [{ id: "d1", name: "Supplier closed", first: day(4), last: day(8), note: "", project: "prj_web", project_name: "Northwind website", version: 1 }],
    }));
    showProjects(`${WEB}/timeline?view=log`);
    const rows = within(await screen.findByRole("region", { name: "Coming up" })).getAllByRole("listitem").map((li) => li.textContent);
    expect(rows).toHaveLength(3);
    expect(rows[0]).toMatch(/Supplier closed\s*starts/);
    expect(rows[1]).toMatch(/Order the tills\s*due\s*You/);
    expect(rows[2]).toMatch(/Supplier closed\s*ends/);
  });
});

describe("the drawing", () => {
  it("says each row's name, dates and state, and folds an epic", async () => {
    const epic = line({ id: "e1", kind: "epic", reference: "WEB-9", title: "Fit out the store", path: "/portal/projects/prj_web/work/WEB-9", state: undefined, start: day(-9), due: day(-2), late: true, counts: { closed: 1, total: 2 } });
    serveProjects(planning({ lines: [epic, line({ epic: "e1", start: day(-3), due: day(6), state: "blocked" })] }));
    showProjects(`${WEB}/timeline?view=time`);
    expect(await screen.findByRole("rowheader", { name: /Fit out the store.*WEB-9.*to.*overdue, 1 of 2 closed/ })).toBeInTheDocument();
    expect(screen.getByRole("rowheader", { name: /Order the tills.*WEB-1.*to.*blocked/ })).toBeInTheDocument();
    await press("Hide the work items of Fit out the store");
    expect(screen.queryByRole("rowheader", { name: /Order the tills/ })).toBeNull();
  });

  it("has closed work without a due date on the day it started, and lets open work go on", async () => {
    serveProjects(planning({ lines: [line({ id: "w1", title: "Order the tills", start: day(-9) }), line({ id: "w2", title: "Old lamps", start: day(-9), state: "closed" }), line({ id: "w3", title: "Before all this", start: day(-900), state: "closed" })] }));
    showProjects(`${WEB}/timeline?view=time`);
    await screen.findByRole("rowheader", { name: /Order the tills/ });
    const bar = (of: string) => [...screen.getByRole("rowheader", { name: new RegExp(of) }).closest("tr")!.querySelectorAll<HTMLElement>("span[title]")].map((b) => ({ ends: parseFloat(b.style.left) + parseFloat(b.style.width), dashed: b.className.includes("border-dashed") }));
    expect(bar("Order the tills")).toEqual([{ ends: expect.closeTo(100, 0), dashed: true }]);
    const [old] = bar("Old lamps");
    expect(old!.ends).toBeLessThan(90);
    expect(old!.dashed).toBe(false);
    expect(bar("Before all this")).toEqual([]);
  });

  it("says that what is planned could not be loaded, and tries again", async () => {
    let up: boolean;
    for (const view of ["time", "log"]) {
      up = false;
      serveProjects(http.get("*/api/v1/portal/projects/:id/timeline/planned", () => (up ? HttpResponse.json({ lines: [line({ due: day(3) })], dates: [], undated: 0 }) : HttpResponse.json({ title: "Internal Server Error", status: 500 }, { status: 500 }))));
      showProjects(`${WEB}/timeline?view=${view}`);
      expect(await screen.findByText("Planned work and dates could not be loaded")).toBeInTheDocument();
      expect(screen.queryByRole("region", { name: "Coming up" })).toBeNull();
      up = true;
      await press("Try again");
      expect(within(await screen.findByRole("region", { name: "Coming up" })).getByText("Order the tills")).toBeInTheDocument();
      expect(screen.queryByText("Planned work and dates could not be loaded")).toBeNull();
      endProjects();
    }
  });

  it("is as it was where nothing is planned", async () => {
    serveProjects(planning({}));
    for (const view of ["time", "log"]) {
      const { container } = showProjects(`${WEB}/timeline?view=${view}`);
      await waitFor(() => expect(container.querySelector(view === "time" ? "table" : "[data-line]")).not.toBeNull());
      expect(screen.queryByRole("region", { name: "Coming up" })).toBeNull();
      expect(screen.queryByText("Planned")).toBeNull();
      cleanup();
    }
  });
});
