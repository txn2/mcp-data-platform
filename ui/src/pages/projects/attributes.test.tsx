import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastSent, serveAttributes } from "@/test/attributeHarness";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { ProjectPage, headerChoices } from "./ProjectPage";
import { ProjectsPage, heldDirectly, inOrder } from "./ProjectsPage";
import { SubProjectsTable } from "./SubProjects";

// Attributes on the Projects pages (#3156): the list's columns, filter and
// order, the sub-project table, the Details tab and a new project.

const wide = window.innerWidth;
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
  Object.defineProperty(window, "innerWidth", { configurable: true, value: wide });
});

const names = () =>
  screen
    .getAllByRole("row")
    .slice(1)
    .map((r) => within(r).getAllByRole("button")[0]!.textContent);

function list(search = "") {
  window.history.replaceState(null, "", `/portal/projects${search}`);
  const sent = serveAttributes();
  signIn("admin@example.com", false);
  const onNavigate = vi.fn();
  renderWithQuery(<ProjectsPage onNavigate={onNavigate} />);
  return { sent, onNavigate };
}

describe("the Projects list", () => {
  it("has a column for each attribute shown in lists, and a value opens all work with it", async () => {
    const { onNavigate } = list();
    for (const c of ["Billing code", "Initial engagement date", "Service level"]) expect(await screen.findByRole("button", { name: c })).toBeInTheDocument();
    expect(screen.queryByText("Client contact")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "ACME-2041" }));
    expect(onNavigate).toHaveBeenCalledTimes(1);
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-project/billing-code/ACME-2041");
  });

  it("lists projects a deployment with no attributes answers without them", async () => {
    const bare = { id: "prj_bare", name: "Bare", description: "", status: "active", role: "lead", created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z" };
    serveAttributes(http.get("*/api/v1/portal/projects", () => HttpResponse.json({ projects: [bare] })));
    signIn("admin@example.com", false);
    renderWithQuery(<ProjectsPage onNavigate={vi.fn()} />);
    expect(await screen.findByRole("button", { name: "Bare" })).toBeInTheDocument();
  });

  it("is put in order by a column, a project with none last both ways", async () => {
    list();
    fireEvent.click(await screen.findByRole("button", { name: /^Initial engagement date/ }));
    expect(names()).toEqual(["Northwind", "Northwind website", "Quarterly reporting"]);
    fireEvent.click(screen.getByRole("button", { name: /^Initial engagement date/ }));
    expect(names()).toEqual(["Northwind website", "Northwind", "Quarterly reporting"]);
  });

  it("keeps the projects that hold the value themselves, not their sub-projects", async () => {
    list("?attr=client-project.billing-code:is:ACME-2041");
    expect(await screen.findByText("Billing code is ACME-2041")).toBeInTheDocument();
    await waitFor(() => expect(names()).toEqual(["Northwind"]));
  });

  it("says nothing matches, and clears the filters", async () => {
    list("?attr=client-project.billing-code:is:NONE-1");
    fireEvent.click(await screen.findByRole("button", { name: "Clear filters" }));
    await waitFor(() => expect(names()).toHaveLength(3));
    expect(window.location.search).toBe("");
  });

  it("shows why a filter is refused", async () => {
    list("?attr=client-project.salary:set");
    expect(await screen.findByText("This filter can't be used")).toBeInTheDocument();
    expect(screen.getByText("Remove it to see your projects.")).toBeInTheDocument();
  });

  it("is cards with the same values on a phone", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    list();
    const item = (await screen.findByRole("button", { name: "Northwind" })).closest("li")!;
    expect(screen.queryByRole("table")).toBeNull();
    expect(item).toHaveTextContent("Billing codeACME-2041");
    expect(item).toHaveTextContent("Your roleLead");
  });

  it("counts only a value held directly, and sorts by name within a tie", () => {
    const direct = { attribute: "g.a", label: "A" };
    expect([...heldDirectly({ one: [direct], two: [{ ...direct, project: "one" }], three: [direct, { attribute: "g.b", label: "B" }] }, ["g.a:set"])]).toEqual(["one", "three"]);
    expect([...heldDirectly({ one: [direct] }, ["g.a:set", "g.b:set"])]).toEqual([]);
    const p = (name: string) => ({ id: name, name, description: "", status: "active" as const, role: "lead" as const, created_by: "", created_at: "", updated_at: "", attributes: [] });
    expect(inOrder([p("b"), p("a")], { by: "role", asc: false }).map((x) => x.name)).toEqual(["a", "b"]);
  });
});

describe("a new project", () => {
  it("asks for the groups every project has, and no other", async () => {
    const { sent } = list();
    fireEvent.click((await screen.findAllByRole("button", { name: "New project" }))[0]!);
    const dialog = await screen.findByRole("dialog", { name: "New project" });
    expect(await within(dialog).findByRole("group", { name: "Client project" })).toBeInTheDocument();
    expect(within(dialog).queryByRole("group", { name: "Project details" })).toBeNull();
    expect(within(dialog).queryByRole("option", { name: "Gold" })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("Name"), { target: { value: "Launch" } });
    fireEvent.change(within(dialog).getByLabelText("Email"), { target: { value: "not an address" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create project" }));
    expect(await within(dialog).findByText("Email: write one address, as name@example.com")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Email")).toHaveValue("not an address");
    expect(lastSent(sent, "POST", "/projects")?.body).toMatchObject({ attributes: { "client-project": { email: [{ value: "not an address" }] } } });
  });
});

describe("a project's Details", () => {
  it("saves attributes without losing what is typed about the project", async () => {
    const sent = serveAttributes();
    signIn("admin@example.com", false);
    renderWithQuery(<ProjectPage path="/projects/prj_report/details" onNavigate={vi.fn()} />);
    fireEvent.change(await screen.findByLabelText("What it is for"), { target: { value: "Half written" } });
    const group = await screen.findByRole("region", { name: "Client project" });
    fireEvent.change(within(group).getByLabelText("Billing code"), { target: { value: "ACME-2099" } });
    fireEvent.click(within(group).getByRole("button", { name: "Save" }));
    await within(group).findByText("Saved");
    expect(lastSent(sent, "PATCH")?.body).toEqual({ attributes: { "client-project": { "billing-code": "ACME-2099" } } });
    expect(screen.getByLabelText("What it is for")).toHaveValue("Half written");
  });

  it("shows the choices of groups every project has beside its name", () => {
    const choice = (key: string, text: string) => ({ key, label: key, type: "choice" as const, visibility: "readers" as const, values: [{ text }] });
    const groups = [
      { key: "a", label: "A", on_every_project: true, held: 1, attributes: [choice("level", "Retainer"), { ...choice("code", "X"), type: "text" as const }] },
      { key: "b", label: "B", held: 1, attributes: [choice("phase", "Build")] },
    ];
    expect(headerChoices({ attributes: { groups, can_write: false, can_manage: false, addable: [] } } as unknown as ProjectView).map((c) => c.text)).toEqual(["Retainer"]);
  });
});

describe("the sub-project table", () => {
  const sub = (id: string, name: string) => ({ id, name, description: "", status: "active", leads: [], item_count: 1, team_size: 2, updated_at: "2026-12-01T00:00:00Z", attributes: [] });
  const view = { id: "prj_acme", role: "lead", sub_projects: [sub("prj_web", "Northwind website"), sub("prj_acme", "Northwind"), sub("prj_none", "Archive")] } as unknown as ProjectView;

  it("has the attributes shown in lists as columns it is put in order by", async () => {
    serveAttributes(http.get("/api/v1/portal/projects", () => HttpResponse.json({ projects: [] })));
    signIn("admin@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(<SubProjectsTable view={view} onNavigate={onNavigate} />);
    fireEvent.click(await screen.findByRole("button", { name: "Billing code" }));
    expect(names()).toEqual(["Northwind", "Northwind website", "Archive"]);
    fireEvent.click(screen.getByRole("button", { name: "ACME-2042" }));
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-project/billing-code/ACME-2042");
  });
});
