import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { renderWithQuery } from "@/test/applicationHarness";
import { ProjectFilter } from "./ProjectFilter";

// The Project filter shows, for each project, how many of the page's items
// the person can open in it (#2990): its sub-projects' included unless
// Include sub-projects is off.
describe("ProjectFilter", () => {
  const asked: string[] = [];
  beforeEach(() => {
    asked.length = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const url = new URL(input, window.location.origin);
        asked.push(url.pathname + url.search);
        const res = await getResponse(handlers, new Request(url, init));
        return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
      }),
    );
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  function option(name: string): HTMLElement {
    return screen.getAllByRole("option").find((o) => o.textContent?.startsWith(name) && !o.textContent.startsWith(`${name} `))!;
  }

  it("counts each project's items of the page's kind once it is opened", async () => {
    renderWithQuery(<ProjectFilter kind="asset" value={{ project: "", sub: true }} onChange={vi.fn()} />);
    const button = await screen.findByRole("button", { name: "Project: Any" });
    expect(asked.some((a) => a.includes("/project-counts"))).toBe(false);
    fireEvent.pointerDown(button, { button: 0, ctrlKey: false });
    await screen.findByRole("listbox", { name: "Projects" });
    expect(await within(option("Northwind website")).findByText("2")).toBeInTheDocument();
    expect(await within(option("Northwind")).findByText("2")).toBeInTheDocument();
    expect(await within(option("Quarterly reporting")).findByText("0")).toBeInTheDocument();
    expect(asked).toContain("/api/v1/portal/project-counts?kind=asset");
  });

  it("leaves out sub-projects' items when Include sub-projects is off", async () => {
    renderWithQuery(<ProjectFilter kind="asset" value={{ project: "", sub: false }} onChange={vi.fn()} />);
    fireEvent.pointerDown(await screen.findByRole("button", { name: "Project: Any" }), { button: 0, ctrlKey: false });
    await screen.findByRole("listbox", { name: "Projects" });
    expect(await within(option("Northwind")).findByText("0")).toBeInTheDocument();
    expect(await within(option("Northwind website")).findByText("2")).toBeInTheDocument();
    expect(asked).toContain("/api/v1/portal/project-counts?kind=asset&sub=0");
  });

  it("shows no counts where the page names no kind", async () => {
    renderWithQuery(<ProjectFilter value={{ project: "", sub: true }} onChange={vi.fn()} />);
    fireEvent.pointerDown(await screen.findByRole("button", { name: "Project: Any" }), { button: 0, ctrlKey: false });
    await screen.findByRole("listbox", { name: "Projects" });
    expect(option("Northwind website").textContent).toBe("Northwind website");
    expect(asked.some((a) => a.includes("/project-counts"))).toBe(false);
  });
});
