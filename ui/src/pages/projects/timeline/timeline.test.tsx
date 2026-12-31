import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { TimelineLine, TimelineLines, TimelineOffered } from "@/api/portal/hooks/projectTimeline";
import { at, endProjects, press, serveProjects, showProjects } from "@/test/projects";

// What a project's Timeline says of comments, sub-projects and what is saved
// over and over (#3735), against the mock portal.

const WEB = "/projects/prj_web";
const SARAH = "sarah.chen@example.com";
const route = (part: string) => `*/api/v1/portal/projects/:id/timeline/${part}`;
const noon = new Date(new Date().setHours(0, 1, 0, 0)).toISOString();
const line = (more: Partial<TimelineLine>): TimelineLine => ({ id: "l1", at: noon, kind: "work", what: "comment", actor: SARAH, project: "prj_web", project_name: "Northwind website", ...more });
const sum = { changes: 1, runs: 0, failed: 0, rolled_back: 0 };
const page = (...lines: TimelineLine[]): TimelineLines => ({ lines, total: lines.length, sum: { ...sum, changes: lines.length }, quiet_runs: 0, from: noon, to: noon });
const answering = (...lines: TimelineLine[]) => http.get(route("lines"), () => HttpResponse.json(page(...lines)));
const listItem = async (text: RegExp) => (await screen.findByText(text)).closest("li")!;
const asked = (sent: { path: string }[], part: string) => sent.filter((r) => r.path.startsWith(`/api/v1/portal/projects/prj_web/timeline/${part}`));

afterEach(() => { endProjects(); vi.unstubAllGlobals(); });

describe("a line", () => {
  it("of a comment says how it begins, with the names of the people in it, and opens it", async () => {
    const path = "/portal/projects/prj_web/work/WEB-23#comment-e1";
    serveProjects(answering(line({ said: [{ text: "commented on " }, { name: "WEB-23 Pick the locations", path }], note: "Ask @marcus.johnson(example.com) about the pier", pictures: [{ resource_id: "r1", name: "pier.png" }] })));
    showProjects(`${WEB}/timeline?view=log`);
    const row = await listItem(/Ask @Marcus Johnson about the pier/);
    expect(row).toHaveTextContent("You commented on WEB-23 Pick the locations");
    expect(within(row).getByRole("link", { name: "WEB-23 Pick the locations" })).toHaveAttribute("href", expect.stringContaining("/projects/prj_web/work/WEB-23#comment-e1"));
  });

  it("of many versions opens to them, and says when it lists the newest alone", async () => {
    const versions = Array.from({ length: 7 }, (_, i) => ({ at: noon, name: `Version ${40 - i}`, path: `/portal/assets/a?version=${40 - i}` }));
    serveProjects(answering(line({ kind: "asset", what: "ver", actor: "", automation: { name: "Hourly stock report" }, said: [{ text: "saved 1,440 versions of " }, { name: "Stock report" }], versions, version_count: 1440 })));
    showProjects(`${WEB}/timeline?view=log`);
    const row = (await screen.findByText("Hourly stock report")).closest("li")!;
    expect(row).toHaveTextContent("Hourly stock report saved 1,440 versions of Stock report");
    await press("Show versions");
    expect(within(row).getAllByRole("link")).toHaveLength(5);
    expect(row).not.toHaveTextContent("These are");
    await press("Show all 7");
    expect(within(row).getAllByRole("link")).toHaveLength(7);
    expect(row).toHaveTextContent("These are 7 of 1,440 versions.");
  });

  it("is copied with the names the page shows", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    serveProjects(answering(
      line({ said: [{ text: "commented on " }, { name: "WEB-23" }], note: "Ask @marcus.johnson(example.com)" }),
      line({ id: "l2", kind: "asset", what: "ver", actor: "", automation: { name: "Hourly stock report" }, said: [{ text: "saved 3 versions of " }, { name: "Stock report" }] }),
    ));
    showProjects(`${WEB}/timeline?view=log`);
    await press("Copy list");
    await waitFor(() => expect(writeText).toHaveBeenCalled());
    const text = String((writeText.mock.calls as unknown as string[][])[0]![0]);
    expect(text).toContain("Sarah Chen commented on WEB-23 (“Ask @Marcus Johnson”)");
    expect(text).toContain("Hourly stock report saved 3 versions of Stock report");
    expect(text).not.toContain("This portal");
  });
});

describe("the sub-projects", () => {
  it("are part of it until they are turned off, and the address keeps that", async () => {
    const sent = serveProjects();
    showProjects(`${WEB}/timeline?view=log`);
    const box = await screen.findByRole("checkbox", { name: "Include sub-projects" });
    expect(box).toBeChecked();
    for (const part of ["lines", "offered"]) expect(asked(sent, part).every((r) => r.path.includes("include_sub_projects=true"))).toBe(true);
    fireEvent.click(box);
    await waitFor(() => expect(at()).toContain("sub=0"));
    await waitFor(() => expect(asked(sent, "lines").pop()!.path).not.toContain("include_sub_projects"));
    cleanup();
    showProjects(`${WEB}/timeline?view=log&sub=0`);
    expect(await screen.findByRole("checkbox", { name: "Include sub-projects" })).not.toBeChecked();
  });

  it("are named on the lines of theirs", async () => {
    serveProjects(answering(line({ project: "prj_other", project_name: "Booking form", said: [{ text: "created " }, { name: "BOO-1 Ask for a name" }] })));
    showProjects(`${WEB}/timeline?view=log`);
    expect(await listItem(/In the sub-project “Booking form”/)).toHaveTextContent("BOO-1");
  });

  it("have to be as empty as the project for it to say that there is nothing yet", async () => {
    const offered = (all: number): TimelineOffered => ({ kinds: [], what: [], people: [], wrong: 0, all, first_at: noon });
    let all = 2;
    serveProjects(http.get(route("offered"), () => HttpResponse.json(offered(all))), answering(line({ kind: "project", what: "made", said: [{ text: "created the project" }] })));
    showProjects(`${WEB}/timeline?view=log`);
    expect(await screen.findByText(/created the project/)).toBeInTheDocument();
    expect(screen.queryByText("No changes yet")).toBeNull();
    cleanup();
    all = 1;
    showProjects(`${WEB}/timeline?view=log`);
    expect(await screen.findByText("No changes yet")).toBeInTheDocument();
  });
});

describe("opened again", () => {
  it("shows what changed meanwhile, however soon that is", async () => {
    let said = "The first word";
    const sent = serveProjects(http.get(route("lines"), () => HttpResponse.json(page(line({ said: [{ text: "commented" }], note: said })))));
    showProjects(`${WEB}/timeline?view=log`, 10_000);
    await screen.findByText(/The first word/);
    fireEvent.mouseDown(await screen.findByRole("tab", { name: /^Details/ }), { button: 0 });
    await waitFor(() => expect(screen.queryByText(/The first word/)).toBeNull());
    said = "The second word";
    const before = asked(sent, "offered").length;
    fireEvent.mouseDown(await screen.findByRole("tab", { name: /^Timeline/ }), { button: 0 });
    expect(await screen.findByText(/The second word/)).toBeInTheDocument();
    expect(asked(sent, "offered").length).toBeGreaterThan(before);
  });
});
