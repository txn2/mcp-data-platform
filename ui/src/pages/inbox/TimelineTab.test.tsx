import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import type { TimelineLine } from "@/api/portal/hooks/projectTimeline";
import { endProjects, serveProjects } from "@/test/projects";
import { renderAt } from "@/test/serve";
import { TimelineTab } from "./TimelineTab";

// The reader's own timeline in the Inbox (#3598), against the mock portal.

const MARCUS = "marcus.johnson@example.com";
const PART = (part: string) => `*/api/v1/portal/my-timeline/${part}`;
const noon = new Date(new Date().setHours(0, 1, 0, 0)).toISOString();
const told = (id: string, kind: string, more: Partial<TimelineLine>): TimelineLine => ({ id, at: noon, kind, what: "told", whole: true, project: "me", project_name: "", ...more });
const show = (address = "/feedback?view=log#timeline") => renderAt(address, ({ currentPath, onNavigate }) => <TimelineTab location={currentPath} onNavigate={onNavigate} />);
const address = () => window.location.pathname.replace(/^\/portal/, "") + window.location.search + window.location.hash;

afterEach(() => { endProjects(); localStorage.removeItem("mock-plan"); });

describe("the Inbox's timeline", () => {
  it("has each notification once, with who did it by name, and opens what it is about", async () => {
    const lines = [
      told("n1", "share", { actor: MARCUS, said: [{ person: MARCUS }, { text: " " }, { name: "shared “Returns” with you", path: "/portal/assets/a1" }] }),
      told("n2", "budget", { said: [{ name: "WEB-12 has used 80% of its hours budget", path: "/portal/projects/prj_web/work/WEB-12" }], note: "32h of 40h" }),
      told("n3", "alert", { said: [{ name: "The store system is slow", path: "https://status.example.com/1" }] }),
      told("n4", "message", { said: [{ name: "A link that runs", path: "javascript:alert(1)" }] }),
    ];
    serveProjects(http.get(PART("lines"), () => HttpResponse.json({ lines, total: 4, sum: { changes: 4, runs: 0, failed: 0, rolled_back: 0 }, quiet_runs: 0, from: noon, to: noon, runs_kept_days: 0 })));
    show();
    const row = (await screen.findByText(/shared “Returns” with you/)).closest("li")!;
    await waitFor(() => expect(row).toHaveTextContent("Shared with you: Marcus Johnson shared “Returns” with you"));
    const budget = screen.getByText(/WEB-12 has used/).closest("li")!;
    expect(budget).toHaveTextContent("“32h of 40h”");
    expect(budget).not.toHaveTextContent("This portal");
    const away = screen.getByRole("link", { name: "The store system is slow" });
    expect([away.getAttribute("href"), away.getAttribute("target"), away.getAttribute("rel")]).toEqual(["https://status.example.com/1", "_blank", "noopener noreferrer"]);
    expect(away).toHaveAccessibleDescription("Opens status.example.com in a new tab");
    expect(within(screen.getByText("A link that runs").closest("li")!).queryByRole("link")).toBeNull();
    fireEvent.click(within(budget).getByRole("link", { name: /WEB-12/ }));
    await waitFor(() => expect(address()).toBe("/projects/prj_web/work/WEB-12"));
  });

  it("is narrowed by type and person, and by nothing a project's is narrowed by alone", async () => {
    const sent = serveProjects();
    show();
    fireEvent.click(await screen.findByRole("button", { name: /^Filters/ }));
    const sheet = await screen.findByRole("dialog", { name: "Filters" });
    expect(within(sheet).getByRole("group", { name: "Type" })).toBeInTheDocument();
    expect(within(sheet).queryByText("Activity")).toBeNull();
    expect(within(sheet).queryByRole("checkbox", { name: /failed runs|sub-projects/ })).toBeNull();
    fireEvent.click(within(sheet).getByRole("checkbox", { name: /^Mentions/ }));
    fireEvent.click(await within(sheet).findByRole("button", { name: /^Show \d+ notifications?$/ }));
    await waitFor(() => expect(address()).toBe("/feedback?view=log&kinds=mention#timeline"));
    await waitFor(() => expect(sent.filter((r) => r.path.startsWith("/api/v1/portal/my-timeline/lines")).pop()!.path).toContain("kind=mention"));
    expect(sent.some((r) => r.path.includes("/my-timeline/runs"))).toBe(false);
  });

  it("has the reader's own work and dates ahead, with their projects", async () => {
    serveProjects(http.get(PART("planned"), () => HttpResponse.json({ undated: 0, dates: [], lines: [{ id: "w1", kind: "work_item", reference: "WEB-1", title: "Order the tills", path: "/portal/projects/prj_web/work/WEB-1", state: "todo", due: "2099-01-01", late: false, project: "prj_web", project_name: "Northwind website" }] })));
    show("/feedback?view=time#timeline");
    expect(within(await screen.findByRole("region", { name: "Coming up" })).getByRole("listitem")).toHaveTextContent(/Order the tills.*Northwind website/);
    expect(await screen.findByRole("rowheader", { name: /Order the tills.*WEB-1.*To Do.*Northwind website/i })).toBeInTheDocument();
    expect(screen.getByRole("rowheader", { name: "Notifications" })).toBeInTheDocument();
  });

  it("says that the reader's own work could not be loaded, over the notifications", async () => {
    serveProjects(http.get(PART("planned"), () => HttpResponse.json({ title: "Internal Server Error", status: 500 }, { status: 500 })));
    show();
    expect(await screen.findByText("Planned work and dates could not be loaded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("says what appears here to somebody with nothing", async () => {
    localStorage.setItem("mock-plan", "none");
    serveProjects();
    show();
    expect(await screen.findByText("Nothing here yet")).toBeInTheDocument();
    expect(screen.getByText(/Notifications, work items and epics assigned to you, and the dates of your projects appear here/)).toBeInTheDocument();
  });
});
