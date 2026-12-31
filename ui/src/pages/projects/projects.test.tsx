import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { DANA, store } from "@/mocks/data/projectStore";
import { act, at, changes, endProjects, menu, pick, press, said, serveProjects, showProjects, type, undo, wasChanged } from "@/test/projects";

afterEach(endProjects);

const WEB = "/projects/prj_web";
const web = () => store.get("prj_web")!;
const reader = () => localStorage.setItem("mock-persona", "analyst");
const PEOPLE = ["sarah.chen@example.com", DANA];

describe("the list of projects", () => {
  it("lists the projects by their levels, and the archived ones apart", async () => {
    serveProjects();
    showProjects("/projects");
    expect(await screen.findByRole("link", { name: "Northwind website" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Spring sale 2025" })).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: /^Archived \d/ }));
    expect(await screen.findByRole("link", { name: "Spring sale 2025" })).toBeInTheDocument();
    expect(at()).toContain("status=archived");
  });

  it("says how many there are, and leads to the archived ones, while a search finds nothing", async () => {
    serveProjects();
    showProjects("/projects?q=zebra");
    const active = [...store.values()].filter((s) => s.summary.status === "active").length;
    expect(await screen.findByText(`0 of ${active} projects`)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: `Active ${active}` })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Archived [1-9]/ })).toBeInTheDocument();
  });

  it("starts a project once what every project has is given, and opens it", async () => {
    const sent = serveProjects();
    showProjects("/projects");
    await press("New project");
    await act("Create project");
    expect(changes(sent).filter((c) => c === "POST /projects")).toEqual([]);
    // The project's own name is first. An attribute of several values asks for a name of each.
    await type("Billing code", "ACME-2050");
    fireEvent.change(screen.getAllByRole("textbox", { name: "Name" })[0]!, { target: { value: "Winter menu" } });
    fireEvent.change(screen.getByLabelText(/^Initial engagement date/), { target: { value: "2026-12-01" } });
    await act("Create project");
    expect(await screen.findByRole("heading", { level: 1, name: "Winter menu" })).toBeInTheDocument();
  });
});

describe("an address from before", () => {
  it("says which filter of the link does not exist any more", async () => {
    serveProjects();
    showProjects("/projects?old=client-project.phase");
    expect(await screen.findByText(/This link included a filter by “Phase” that no longer exists/)).toBeInTheDocument();
    await press("Close");
    await waitFor(() => expect(at()).toBe("/projects"));
  });
});

describe("the frame of a project", () => {
  it("says what a lost project is, and leads back to the list", async () => {
    serveProjects();
    showProjects("/projects/prj_gone");
    expect(await screen.findByText("You do not have access, or the project does not exist")).toBeInTheDocument();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("offers a reader nothing to add", async () => {
    reader();
    serveProjects();
    showProjects(WEB);
    expect(await screen.findByRole("heading", { level: 1, name: "Northwind website" })).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /^You are a viewer/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Add(?! to favorites)/ })).toBeNull();
  });
});

describe("the overview", () => {
  it("takes a thing out of the project, and puts it back", async () => {
    serveProjects();
    showProjects(WEB);
    const has = () => web().links.some((l) => l.kind === "prompt" && l.item === "brand-voice");
    await menu("More actions for Write product copy in the brand voice", /^Remove from project…/);
    const window = screen.queryByRole("dialog") ?? await screen.findByRole("dialog");
    fireEvent.click(within(window).getByRole("button", { name: /^Remove/ }));
    await waitFor(() => expect(has()).toBe(false));
    undo();
    await waitFor(() => expect(has()).toBe(true));
  });

  it("offers to take out only what the server lets this person take out", async () => {
    serveProjects(http.get("*/projects/:id/items/list", () => HttpResponse.json({
      items: [{ kind: "prompt", id: "a", name: "Mine to take", facts: {}, can_take_out: true }, { kind: "prompt", id: "b", name: "Not mine", path: "/portal/prompts/b", facts: {} }],
      total: 2, all: 2, below: 0, hidden: 3, hidden_kinds: { resource: 3 }, filters: { kind: [{ value: "prompt", count: 2 }] },
    })));
    showProjects(WEB);
    await menu("More actions for Not mine");
    expect(await screen.findByRole("menuitem", { name: "Copy link" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /Remove/ })).toBeNull();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    await menu("More actions for Mine to take", /^Remove from project…/);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("3 items not shown because you do not have access.")).toBeInTheDocument();
  });

  it("keeps the other parts when one is not read", async () => {
    serveProjects(http.get("*/projects/:id/items/list", () => HttpResponse.json({ detail: "it is busy" }, { status: 503 })));
    showProjects(WEB);
    expect((await screen.findAllByRole("button", { name: "Try again" })).length).toBeGreaterThan(0);
    expect(screen.getByRole("region", { name: "Progress" })).toHaveTextContent("2 overdue");
  });
});

describe("the knowledge of a project", () => {
  const TILLS = `${WEB}/knowledge/kp_web_tills`;

  it("reads a page, and opens another from the list", async () => {
    serveProjects();
    showProjects(TILLS);
    expect(await screen.findByRole("heading", { name: "The tills" })).toBeInTheDocument();
    expect(await screen.findByText(/^Used by/)).toHaveTextContent(/Used by WEB-\d+ .+, WEB-\d+ /);
    fireEvent.click(within(screen.getByRole("region", { name: "All pages" })).getByRole("button", { name: "Suppliers" }));
    await waitFor(() => expect(at()).toBe(`${WEB}/knowledge/kp_web_suppliers`));
  });

  it("shows a file that was opened inside on the whole screen, and goes back", async () => {
    const asset = { id: "ast-008", name: "Regional Sales Summary", owner_email: DANA, content_type: "text/plain", size_bytes: 5, tags: [], provenance: {}, current_version: 1, created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" };
    serveProjects(http.get("*/api/v1/portal/assets/ast-008", () => HttpResponse.json(asset)), http.get("*/api/v1/portal/assets/ast-008/content", () => new HttpResponse("hello", { headers: { "Content-Type": "text/plain" } })));
    showProjects(`${WEB}/knowledge?open=asset:ast-008`);
    await menu("More actions for this item", "Full screen");
    const whole = await screen.findByRole("dialog", { name: "Regional Sales Summary" });
    fireEvent.click(within(whole).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByRole("heading", { level: 2, name: "Regional Sales Summary" })).toBeInTheDocument();
  });

  it("shows a page that was opened through a link as it is after it was edited there", async () => {
    const tills = () => web().pages.find((p) => p.id === "kp_web_tills")!;
    serveProjects(http.get("*/api/v1/portal/knowledge-pages/kp_web_tills", () => HttpResponse.json({ ...tills(), current_version: tills().version ?? 1 })));
    showProjects(`${WEB}/knowledge/kp_web_suppliers?open=knowledge_page:kp_web_tills`, 10_000);
    const opened = async () => within(await screen.findByRole("region", { name: "Opened items" }));
    fireEvent.click(await (await opened()).findByRole("button", { name: "Edit" }));
    await type("Title", "The tills, every morning");
    await press("Save");
    expect(await (await opened()).findByRole("heading", { name: "The tills, every morning" })).toBeInTheDocument();
  });

  it("keeps both texts when somebody else saved first", async () => {
    serveProjects(http.put("*/projects/:id/pages/:page", () => wasChanged()));
    showProjects(`${TILLS}?edit=1`);
    await type("Title", "The tills, every morning");
    await press("Save");
    expect((await screen.findAllByText(/Marcus Johnson/)).length).toBeGreaterThan(0);
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue("The tills, every morning");
    expect(at()).toContain("edit=1");
  });

  it("deletes a page after it was asked, and takes that back", async () => {
    serveProjects();
    showProjects(`${WEB}/knowledge/kp_web_suppliers`);
    await menu("More actions for this page", "Delete…");
    await act(/^Delete/);
    const there = () => web().pages.some((p) => p.id === "kp_web_suppliers");
    await waitFor(() => expect(there()).toBe(false));
    undo();
    await waitFor(() => expect(there()).toBe(true));
  });

  it("is only read by a viewer", async () => {
    reader();
    serveProjects();
    showProjects(TILLS);
    expect(await screen.findByRole("heading", { name: "The tills" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Edit$|^Add a page|^Order of these/ })).toBeNull();
  });
});

describe("the team", () => {
  it("adds somebody with a role", async () => {
    const sent = serveProjects();
    showProjects(`${WEB}/team?new=person`);
    await act("Add");
    expect(await screen.findByText("Select at least one person or persona.")).toBeInTheDocument();
    await pick(/^People and personas/, /Priya/, "priya");
    await act(/^Add 1|^Add Priya|^Add/);
    await waitFor(() => expect(changes(sent)).toContain(`POST ${WEB}/members`));
    expect(web().members.some((m) => m.email === "priya.patel@example.com")).toBe(true);
  });

  it("changes a role where it is shown, and takes it back", async () => {
    serveProjects();
    showProjects(`${WEB}/team`);
    const role = () => web().members.find((m) => m.email === DANA)?.role;
    await menu("Role of Marcus Johnson: Member", /^Viewer/);
    await waitFor(() => expect(role()).toBe("viewer"));
    undo();
    await waitFor(() => expect(role()).toBe("member"));
  });

  it("says who is counted on its tab", async () => {
    serveProjects();
    showProjects(`${WEB}/team`);
    expect(await screen.findByRole("region", { name: /^Project team/ })).toHaveTextContent(/In total, \d+ people can open this project\./);
  });

  it("asks before it removes somebody", async () => {
    serveProjects();
    showProjects(`${WEB}/team`);
    await press("Remove Lisa Chang");
    expect(web().members).toHaveLength(3);
    await act("Remove");
    await waitFor(() => expect(web().members.map((m) => m.email)).toEqual(PEOPLE));
  });

  it("shows a viewer who is on it, and changes nothing", async () => {
    reader();
    serveProjects();
    showProjects(`${WEB}/team`);
    expect(await screen.findByRole("link", { name: DANA })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Role of|^Remove|^Add people/ })).toBeNull();
  });
});

describe("the details", () => {
  it("changes the name, and says who was first when that is refused", async () => {
    serveProjects(http.patch("*/projects/prj_web", () => wasChanged(), { once: true }));
    showProjects(`${WEB}/details`);
    await press("Edit the name and purpose");
    await type("Name", "Northwind shop");
    await act("Save");
    expect(await screen.findByText("This project was changed")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Northwind shop");
  });

  it("says that another project has the same key", async () => {
    serveProjects();
    const other = [...store.values()].find((s) => s.summary.id !== "prj_web" && s.summary.status === "active")!;
    showProjects(`${WEB}/details`);
    await press("Change key");
    await type("Key", other.key);
    expect(await screen.findByText(`“${other.summary.name}” uses ${other.key} as well. Searches for ${other.key}-42 will find items in both projects.`)).toBeInTheDocument();
  });

  it("asks where a project moves to, and reports no failure before there is one", async () => {
    serveProjects();
    showProjects(`${WEB}/details`);
    await press("Move…");
    const sheet = await screen.findByRole("dialog", { name: /^Move/ });
    expect(within(sheet).getByRole("radio", { name: "Sub-project of another project" })).toBeChecked();
    expect(within(sheet).queryByRole("alert")).toBeNull();
  });

  it("leads to the changes of the attributes", async () => {
    serveProjects();
    showProjects(`${WEB}/details`);
    await menu("More actions for Client project", "View history");
    await waitFor(() => expect(at()).toBe(`${WEB}/timeline?view=log&range=all&what=project:attr`));
  });

  it("deletes a project only after its name was typed", async () => {
    serveProjects();
    showProjects("/projects/prj_report/details");
    await press("Delete…");
    const sure = await screen.findByRole("button", { name: "Delete project" });
    expect(sure).toBeDisabled();
    fireEvent.change(within(screen.getByRole("dialog")).getByRole("textbox"), { target: { value: "Quarterly reporting" } });
    fireEvent.click(sure);
    await waitFor(() => expect(store.has("prj_report")).toBe(false));
    expect(at()).toBe("/projects");
  });

  it("says why a project with others under it is not deleted", async () => {
    serveProjects();
    showProjects(`${WEB}/details`);
    await press("Delete…");
    expect(await screen.findByText("This project cannot be deleted yet")).toBeInTheDocument();
  });

  it("is only read by a viewer", async () => {
    reader();
    serveProjects();
    showProjects(`${WEB}/details`);
    expect(await screen.findByRole("region", { name: "About this project" })).toBeInTheDocument();
    expect(await screen.findByRole("region", { name: "Client project" })).toHaveTextContent("ACME-2042");
    expect(screen.queryByRole("button", { name: /^Edit|^Change|^Move|^Delete|^Archive|^Take out/ })).toBeNull();
  });
});

describe("the resources", () => {
  it("lists what is linked from elsewhere, and takes it out", async () => {
    serveProjects();
    showProjects(`${WEB}/resources`);
    await menu("More actions for SQL Style Guide", /^Remove from project…/);
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: /^Remove/ }));
    await waitFor(() => expect(web().links.some((l) => l.item === "res-001")).toBe(false));
  });

  it("says what each webhook source keeps", async () => {
    serveProjects();
    showProjects(`${WEB}/resources`);
    const files = await screen.findByRole("region", { name: "Webhook files" });
    expect(within(files).getByRole("listitem")).toHaveTextContent("Keeps one file per hour, containing all received events. 12 files, 40 KB. Latest file");
    await menu("More actions for email-events", /^Remove from project…/);
    expect(await screen.findByText(/The source continues to work and its files remain in Resources\./)).toBeInTheDocument();
  });
});

describe("the timeline", () => {
  it("is a drawing or a list, and keeps that and the span in its address", async () => {
    serveProjects();
    showProjects(`${WEB}/timeline`);
    expect(await screen.findByRole("heading", { name: /\d+ changes, \d+ runs/ })).toBeInTheDocument();
    await press("7 days");
    await waitFor(() => expect(at()).toContain("range=7"));
    // Shortly after midnight the newest changes are of yesterday.
    expect((await screen.findAllByRole("heading", { name: /^(Today|Yesterday)$/ })).length).toBeGreaterThan(0);
  });

  it("finds by word, and says when nothing fits", async () => {
    serveProjects();
    showProjects(`${WEB}/timeline?view=log&q=zebra`);
    expect(await screen.findByRole("textbox", { name: "Search timeline" }).catch(() => screen.findByRole("searchbox"))).toHaveValue("zebra");
    await waitFor(() => expect(screen.queryByRole("link", { name: /WEB-5/ })).toBeNull());
  });
});

describe("leaving", () => {
  it("says what was undone", async () => {
    serveProjects();
    showProjects(`${WEB}/details`);
    await press("Remove Quarterly reporting");
    await waitFor(() => expect(said()).toContain("removed"));
    expect(web().related).toEqual([]);
    undo();
    await waitFor(() => expect(web().related).toHaveLength(1));
  });
});
