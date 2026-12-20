import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { projectTimelineHandlers } from "@/mocks/handlers/projectTimeline";
import type { SentRequest } from "@/test/applicationHarness";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { serveAttributes } from "@/test/attributeHarness";
import { ProjectTimeline } from "./ProjectTimeline";

// #3159: a project's Timeline tab over the mocks the dev portal uses.

const viewOf = (id: string, children: { id: string; name: string }[] = []) => ({ id, name: "Northwind website", created_at: "2026-12-08T15:00:00Z", role: "lead", children }) as unknown as ProjectView;

let sent: SentRequest[];
let opened: string[];
let address: string;

/** Tab is the page with the shell's part played: an address under the timeline shows there, any other is one opened. */
function Tab({ view, start }: { view: ProjectView; start: string }) {
  const [location, setLocation] = useState(start);
  address = location;
  return <ProjectTimeline view={view} location={location} onNavigate={(to) => (to.startsWith(`/projects/${view.id}/timeline`) ? setLocation(to) : opened.push(to))} />;
}

function show(query = "", view = viewOf("prj_web"), ...before: HttpHandler[]) {
  sent = serveAttributes(...before, ...projectTimelineHandlers);
  return renderWithQuery(<Tab view={view} start={`/projects/${view.id}/timeline${query}`} />);
}

const asked = (part: string) => sent.filter((r) => r.path.includes(`/timeline${part}?`));
const chart = () => screen.findByRole("group", { name: "Timeline of the project" });

beforeEach(() => {
  opened = [];
  signIn("admin@example.com", true);
});

describe("the drawing", () => {
  it("opens a mark to its entries, each with a link", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: /^Applications, .*(changes|rollback)$/ }));
    const panel = await screen.findByRole("region", { name: /^(Applications, |Rollback)/ });
    const [first] = await within(panel).findAllByRole("button", { name: /^Open release: booking prod rolled back/ });
    fireEvent.click(first!);
    expect(opened).toEqual(["/applications/app-shop/releases"]);
    fireEvent.click(within(panel).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("marks a failed run and the runs of each day, and says how long runs are kept", async () => {
    show("?range=week");
    fireEvent.click(await screen.findByRole("button", { name: /^Automations, .*: failed run$/ }));
    expect(screen.getByTestId("run-bars").querySelectorAll("rect")).toHaveLength(3);
    expect(screen.getByText(/Runs are kept for 365 days\./)).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("button", { name: /Nightly inventory sync: 24 runs, 1 failed/ }));
    expect(await screen.findAllByRole("button", { name: "Open run" })).toHaveLength(5);
    fireEvent.click(screen.getByRole("button", { name: "Show all 24" }));
    expect(screen.getAllByRole("button", { name: "Open run" })).toHaveLength(24);
    expect(screen.getByText("failed")).toBeInTheDocument();
  });

  it("moves between marks and opens one by keyboard", async () => {
    show();
    const [first] = await screen.findAllByRole("button", { name: /^Project, / });
    act(() => first!.focus());
    fireEvent.keyDown(first!, { key: "ArrowDown" });
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^Sites, /);
    fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    expect(await screen.findByRole("region", { name: /^Sites, / })).toBeInTheDocument();
  });

  it("zooms by button, key and wheel, and the address keeps the range", async () => {
    show("?range=week");
    fireEvent.click(await screen.findByRole("button", { name: "Zoom in" }));
    const zoomed = new URLSearchParams(address.split("?")[1]);
    const span = Date.parse(zoomed.get("to")!) - Date.parse(zoomed.get("from")!);
    expect(span).toBeCloseTo((7 * 24 * 3600 * 1000) / 1.6, -2);
    const before = address;
    fireEvent.keyDown(await chart(), { key: "-" });
    await waitFor(() => expect(address).not.toBe(before));
    const after = address;
    fireEvent.wheel(await chart(), { deltaY: -40, clientX: 300 });
    await waitFor(() => expect(address).not.toBe(after));
    expect(asked("/marks").slice(-1)[0]!.path).toContain(new URLSearchParams(address.split("?")[1]).get("from")!.slice(0, 10));
  });

  it("is dragged, and the click that ends a drag opens nothing", async () => {
    show("?range=month");
    const host = await chart();
    const mark = await screen.findByRole("button", { name: /^Applications, / });
    fireEvent.pointerDown(mark, { pointerId: 1, clientX: 400, buttons: 1 });
    fireEvent.pointerMove(host, { pointerId: 1, clientX: 500, buttons: 1 });
    fireEvent.pointerUp(host, { pointerId: 1, clientX: 500 });
    fireEvent.click(mark);
    expect(screen.queryByRole("region")).toBeNull();
    await waitFor(() => expect(address).toContain("from="));
    expect(Date.parse(new URLSearchParams(address.split("?")[1]).get("to")!)).toBeLessThan(Date.now());
  });

  it("says when a new project was made, and nothing about marks it has none of", async () => {
    show("", viewOf("prj_report"));
    expect(await screen.findByText(/Changes to the project and its work show here as they happen\./)).toBeInTheDocument();
    expect(screen.queryByText(/Runs are kept/)).toBeNull();
    expect(screen.queryByText("Sites")).toBeNull();
  });
});

describe("the log", () => {
  it("lists every change under its day, with who and where, and labels what came before the link", async () => {
    show("?view=log");
    const row = (await screen.findByText(/published to dev, release 14/)).closest("tr")!;
    expect(row).toHaveTextContent(/agent for .*dana/i);
    expect(row).toHaveTextContent("Booking form on the home page");
    fireEvent.click(within(row).getByRole("button", { name: /^Open release/ }));
    expect(opened).toEqual(["/sites/northwind-www/releases/14"]);
    expect(screen.getAllByText("Before it joined the project")).toHaveLength(1);
  });

  it("restores the filters its address names", async () => {
    show("?view=log&range=quarter&kinds=application&actions=rolled_back&person=sam%40example.com");
    expect(await screen.findByText(/rolled back from release 5/)).toBeInTheDocument();
    expect(screen.queryByText(/promoted to prod/)).toBeNull();
    expect(screen.getByRole("button", { name: "Kind: Applications" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Action: Rolled back" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Quarter" })).toHaveAttribute("aria-pressed", "true");
  });

  it("offers to clear filters that leave nothing", async () => {
    show("?view=log&kinds=prompt");
    expect(await screen.findByText("No changes match these filters.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(await screen.findByText(/promoted to prod, release 14/)).toBeInTheDocument();
    expect(address).toBe("/projects/prj_web/timeline?view=log");
  });

  it("includes the sub-projects, each entry labelled with its own", async () => {
    show("?view=log", viewOf("prj_acme", [{ id: "prj_web", name: "Northwind website" }]));
    expect(await screen.findByRole("cell", { name: "Created Northwind" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", { name: "Include sub-projects" }));
    expect((await screen.findAllByText("Northwind website")).length).toBeGreaterThan(5);
    expect(address).toContain("sub=1");
  });

  it("reads the next page on request", async () => {
    const page = (id: string) => ({ id, at: "2026-12-01T10:00:00Z", kind: "project", action: "linked", agent: false, summary: `Change ${id}`, project: "prj_web", project_name: "W" });
    show(
      "?view=log",
      viewOf("prj_web"),
      http.get("*/projects/prj_web/timeline", ({ request }) =>
        HttpResponse.json(new URL(request.url).searchParams.get("cursor") === "two" ? { entries: [page("b")], runs_kept_days: 365 } : { entries: [page("a")], next_cursor: "two", runs_kept_days: 365 }),
      ),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Load more" }));
    expect(await screen.findByText("Change b")).toBeInTheDocument();
    expect(screen.getByText("Change a")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  });

  it("copies every entry the filters leave as Markdown", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    show("?view=log&kinds=site");
    fireEvent.click(await screen.findByRole("button", { name: "Copy as Markdown" }));
    await waitFor(() => expect(writeText).toHaveBeenCalled());
    const text = String(writeText.mock.calls[0]![0]);
    expect(text).toContain("northwind-www promoted to prod, release 14");
    expect(text).not.toContain("booking");
  });

  it("shows a refusal as the server worded it", async () => {
    show("?view=log", viewOf("prj_gone"));
    expect(await screen.findByText(/no project "prj_gone"/)).toBeInTheDocument();
  });
});

describe("on a phone", () => {
  beforeEach(() => vi.stubGlobal("innerWidth", 400));
  afterEach(() => vi.unstubAllGlobals());

  it("lists the log as cards, with the filters behind one button that counts them", async () => {
    show("?view=log&kinds=site");
    expect(await screen.findByText(/promoted to prod, release 14/)).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("button", { name: "Quarter" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Filters: 1" }));
    const sheet = await screen.findByRole("dialog", { name: "Filters" });
    expect(within(sheet).getByRole("button", { name: "Kind: Sites" })).toBeInTheDocument();
    fireEvent.click(within(sheet).getByRole("button", { name: "Clear all" }));
    expect(address).toBe("/projects/prj_web/timeline?view=log");
  });
});
