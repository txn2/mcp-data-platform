import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { projectHandlers } from "@/mocks/handlers/projects";
import {
  renderWithQuery,
  signIn,
  type SentRequest,
} from "@/test/applicationHarness";
import { ProjectFieldsCard, usesText } from "@/pages/settings/ProjectFieldsCard";
import type { ProjectItem, ProjectSummary } from "@/api/portal/hooks/projects";
import { ProjectsPage, matches, ordered } from "./ProjectsPage";
import { ProjectPage, readProjectPath } from "./ProjectPage";
import { sourceFiles } from "./ProjectResources";
import { chipsFor } from "./LinkItemDialog";
import { unwritten } from "./ProjectOverview";
import { inApp, matchesItem, sortItems } from "./ItemSection";

// The Projects pages (#2892) against the same MSW handlers the dev mock
// server and the screenshots use.

// The personas a Lead picks from (#2988), one of them external.
const SHARE_PERSONAS = [
  { name: "designers", display_name: "Designers", member_count: 4 },
  { name: "editors", display_name: "Editors", member_count: 2 },
  {
    name: "client-a",
    display_name: "Client A",
    external: true,
    member_count: 3,
  },
];

const DECISIONS = {
  id: "kp_web_decisions",
  title: "Decisions",
  summary: "",
  body: "Logo option C",
  tags: [],
  updated_at: "2026-12-01T00:00:00Z",
};

/** Hold is how serve answers one change: after wait settles, and with answer in place of the mock's when it gives one. */
interface Hold {
  wait?: Promise<void>;
  answer?: () => Response;
}

function serve(
  hold: (method: string, path: string) => Hold | undefined = () => undefined,
): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body =
        typeof init?.body === "string"
          ? (JSON.parse(init.body) as unknown)
          : undefined;
      sent.push({
        method: init?.method ?? "GET",
        path: url.pathname + url.search,
        body,
      });
      const held = hold(init?.method ?? "GET", url.pathname + url.search);
      if (held?.wait) await held.wait;
      if (held?.answer) return held.answer();
      // The knowledge editor reads a project page through the knowledge pages route, as any page.
      if (url.pathname.endsWith("/knowledge-pages/kp_web_decisions"))
        return new Response(JSON.stringify(DECISIONS), { status: 200 });
      if (url.pathname.endsWith("/share-personas"))
        return new Response(JSON.stringify({ personas: SHARE_PERSONAS }), {
          status: 200,
        });
      const res = await getResponse(projectHandlers, new Request(url, init));
      return (
        res ??
        new Response(JSON.stringify({ resources: [], total: 0 }), {
          status: 200,
        })
      );
    }),
  );
  return sent;
}

afterEach(() => vi.unstubAllGlobals());

/** last is the most recent request sent with method. */
function last(sent: SentRequest[], method: string): SentRequest | undefined {
  const all = sent.filter((r) => r.method === method);
  return all[all.length - 1];
}

const summary = (
  id: string,
  name: string,
  parent?: string,
): ProjectSummary => ({
  id,
  name,
  description: "",
  status: "active",
  parent_id: parent,
  created_by: "",
  created_at: "",
  updated_at: "",
  role: "lead",
});

describe("project helpers", () => {
  it("reads a project address", () => {
    expect(readProjectPath("/projects/prj_1")).toEqual({
      id: "prj_1",
      tab: "overview",
      page: "",
    });
    expect(readProjectPath("/projects/prj_1/knowledge/kp_2")).toEqual({
      id: "prj_1",
      tab: "knowledge",
      page: "kp_2",
    });
    expect(readProjectPath("/projects/prj_1/team")).toEqual({
      id: "prj_1",
      tab: "team",
      page: "",
    });
    expect(readProjectPath("/projects/prj_1/nonsense")).toEqual({
      id: "prj_1",
      tab: "overview",
      page: "",
    });
  });

  it("lists sub-projects under their parent and searches names", () => {
    const all = [
      summary("b", "Child", "a"),
      summary("a", "Parent"),
      summary("c", "Orphan", "gone"),
    ];
    expect(ordered(all).map((r) => [r.project.id, r.depth])).toEqual([
      ["a", 0],
      ["b", 1],
      ["c", 0],
    ]);
    expect(matches(summary("x", "Northwind website"), "WEBSITE")).toBe(true);
    expect(matches(summary("x", "Northwind"), "board")).toBe(false);
  });

  it("sorts and searches linked items and strips the portal prefix", () => {
    const it = (name: string, owner: string): ProjectItem => ({
      kind: "asset",
      id: name,
      name,
      facts: { owner },
    });
    const items = [it("b", "zed@example.com"), it("a", "amy@example.com")];
    expect(sortItems(items, (x) => x.name, true).map((x) => x.id)).toEqual([
      "a",
      "b",
    ]);
    expect(
      sortItems(items, (x) => String(x.facts.owner), false).map((x) => x.id),
    ).toEqual(["b", "a"]);
    expect(matchesItem(items[0]!, "zed")).toBe(true);
    expect(matchesItem(items[0]!, "nobody")).toBe(false);
    expect(inApp("/portal/assets/a")).toBe("/assets/a");
    expect(inApp(undefined)).toBe("");
  });
});

describe("ProjectsPage", () => {
  it("lists projects with sub-projects under their parent and opens one", async () => {
    serve();
    signIn("admin@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(<ProjectsPage onNavigate={onNavigate} />);
    const rows = await screen.findAllByRole("row");
    const names = rows
      .slice(1)
      .map((r) => within(r).getAllByRole("button")[0]!.textContent);
    expect(names.indexOf("Northwind website")).toBe(
      names.indexOf("Northwind") + 1,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Quarterly reporting" }),
    );
    expect(onNavigate).toHaveBeenCalledWith("/projects/prj_report");

    fireEvent.change(screen.getByLabelText("Search projects"), {
      target: { value: "board" },
    });
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Northwind" })).toBeNull(),
    );
    expect(
      screen.getByRole("button", { name: "Quarterly reporting" }),
    ).toBeInTheDocument();
  });

  it("starts a project with its fields and opens it", async () => {
    const sent = serve();
    signIn("admin@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(<ProjectsPage onNavigate={onNavigate} />);
    await screen.findByRole("button", { name: "Northwind" });
    fireEvent.click(screen.getAllByRole("button", { name: "New project" })[0]!);
    const dialog = await screen.findByRole("dialog", { name: "New project" });
    fireEvent.change(within(dialog).getByLabelText("Name"), {
      target: { value: "Launch" },
    });
    fireEvent.change(await within(dialog).findByLabelText(/Billing code/), {
      target: { value: "NW-1" },
    });
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Create project" }),
    );
    await waitFor(() =>
      expect(onNavigate).toHaveBeenCalledWith(
        expect.stringMatching(/^\/projects\/prj_/),
      ),
    );
    const post = sent.find(
      (r) => r.method === "POST" && r.path === "/api/v1/portal/projects",
    );
    expect(post?.body).toMatchObject({
      name: "Launch",
      fields: { fld_billing: "NW-1" },
    });
  });
});

describe("ProjectPage", () => {
  it("shows the brief and a section per kind, narrowed by one search", async () => {
    serve();
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web" onNavigate={vi.fn()} />,
    );
    expect(
      await screen.findByRole("heading", { name: "Brief" }),
    ).toBeInTheDocument();
    for (const title of [
      /^Sites/,
      /^Applications/,
      /^Automations/,
      /^Assets and collections/,
      /^Prompts/,
    ]) {
      expect(screen.getByRole("heading", { name: title })).toBeInTheDocument();
    }
    expect(screen.queryByRole("heading", { name: /^Connections/ })).toBeNull();

    fireEvent.change(screen.getByLabelText("Find in this project"), {
      target: { value: "competitor" },
    });
    await waitFor(() =>
      expect(screen.queryByRole("heading", { name: /^Sites/ })).toBeNull(),
    );
    expect(
      screen.getByRole("button", { name: "Competitor research" }),
    ).toBeInTheDocument();
  });

  it("sorts a section by a column and removes an item", async () => {
    const sent = serve();
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web" onNavigate={vi.fn()} />,
    );
    const section = (
      await screen.findByRole("heading", { name: /^Assets and collections/ })
    ).closest("section")!;
    const names = () =>
      within(section)
        .getAllByRole("row")
        .slice(1)
        .map((r) => within(r).getAllByRole("button")[0]!.textContent);
    expect(names()[0]).toBe("Brand collection");
    fireEvent.click(within(section).getByRole("button", { name: /^Name/ }));
    expect(names()[0]).toBe("Sitemap and flows");
    fireEvent.click(
      within(section).getByRole("button", {
        name: "Remove Competitor research from the project",
      }),
    );
    // Removing asks first; nothing is sent until it is confirmed.
    const dialog = await screen.findByRole("dialog");
    expect(sent.some((r) => r.method === "DELETE")).toBe(false);
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    await waitFor(() =>
      expect(
        sent.some(
          (r) =>
            r.method === "DELETE" &&
            r.path.includes("/links?kind=asset&item=ast_research"),
        ),
      ).toBe(true),
    );
  });

  it("adds a persona to the team and changes a role", async () => {
    const sent = serve();
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web/team" onNavigate={vi.fn()} />,
    );
    expect(
      await screen.findByRole("heading", { name: "From the projects above" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Everyone in analyst")).toBeInTheDocument();
    // Chosen from the platform's own list, never typed (#2988); an external
    // persona is shown and cannot be chosen.
    fireEvent.change(screen.getByLabelText("Add people or personas"), {
      target: { value: "client" },
    });
    const external = await screen.findByRole("option", { name: /Client A/ });
    expect(external).toHaveTextContent(
      "External persona: its people cannot be on a project",
    );
    expect(external).toHaveAttribute("aria-disabled", "true");
    fireEvent.mouseDown(external);
    expect(sent.find((r) => r.method === "PUT")).toBeUndefined();
    fireEvent.change(screen.getByLabelText("Add people or personas"), {
      target: { value: "design" },
    });
    fireEvent.mouseDown(
      await screen.findByRole("option", { name: /Designers/ }),
    );
    await waitFor(() =>
      expect(sent.find((r) => r.method === "PUT")?.body).toEqual({
        persona: "designers",
        role: "member",
      }),
    );
    fireEvent.change(screen.getByLabelText("Role of lee@example.com"), {
      target: { value: "member" },
    });
    await waitFor(() =>
      expect(last(sent, "PUT")?.body).toMatchObject({
        email: "lee@example.com",
        role: "member",
      }),
    );
  });

  it("puts a refused team change back and says why (#3000)", async () => {
    const refusal = (detail: string) => () =>
      new Response(JSON.stringify({ detail }), { status: 409 });
    serve((method, path) => {
      if (method === "DELETE" && path.includes("email=dana"))
        return {
          answer: refusal(
            "dana@example.com is the last named Lead of Website; make someone else Lead first.",
          ),
        };
      if (method === "PUT" && path.includes("/members"))
        return { answer: refusal('there is no persona named "editors"') };
      return undefined;
    });
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web/team" onNavigate={vi.fn()} />,
    );
    await screen.findByRole("heading", { name: /^On this project/ });
    const own = () => screen.getByRole("region", { name: /On this project/ });
    const rows = () =>
      within(own())
        .getAllByRole("row")
        .slice(1)
        .map((r) => within(r).getAllByRole("cell")[0]!.textContent);
    const before = rows();

    fireEvent.click(
      screen.getByRole("button", { name: "Remove dana@example.com" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "dana@example.com was not removed: dana@example.com is the last named Lead of Website; make someone else Lead first.",
    );
    expect(rows()).toEqual(before);

    const was = (
      screen.getByLabelText("Role of lee@example.com") as HTMLSelectElement
    ).value;
    fireEvent.change(screen.getByLabelText("Role of lee@example.com"), {
      target: { value: was === "lead" ? "viewer" : "lead" },
    });
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        "The role of lee@example.com was not changed",
      ),
    );
    expect(screen.getByLabelText("Role of lee@example.com")).toHaveValue(was);

    fireEvent.change(screen.getByLabelText("Add people or personas"), {
      target: { value: "edit" },
    });
    fireEvent.mouseDown(await screen.findByRole("option", { name: /Editors/ }));
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        'Everyone in editors was not added: there is no persona named "editors"',
      ),
    );
    expect(rows()).toEqual(before);
  });

  it("shows each team change while it saves (#3000)", async () => {
    const release: (() => void)[] = [];
    const held = (): Hold => ({
      wait: new Promise<void>((r) => release.push(r)),
    });
    const sent = serve((method, path) =>
      path.includes("/members") && method !== "GET" ? held() : undefined,
    );
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web/team" onNavigate={vi.fn()} />,
    );
    await screen.findByRole("heading", { name: /^On this project/ });
    const own = () => screen.getByRole("region", { name: /On this project/ });

    // Added: the row is there at once, tinted and saving; adding waits for it.
    fireEvent.change(screen.getByLabelText("Add people or personas"), {
      target: { value: "edit" },
    });
    fireEvent.mouseDown(await screen.findByRole("option", { name: /Editors/ }));
    const added = await within(own()).findByRole("row", {
      name: /Everyone in editors/,
    });
    expect(added).toHaveAttribute("aria-busy", "true");
    expect(within(added).getByText("Saving…")).toBeInTheDocument();
    expect(
      within(added).getByLabelText("Role of Everyone in editors"),
    ).toBeDisabled();
    expect(screen.getByLabelText("Add people or personas")).toBeDisabled();
    expect(screen.getByLabelText("Role")).toBeDisabled();

    // Removed: the row leaves at once and a line says it is being removed.
    fireEvent.click(
      screen.getByRole("button", { name: "Remove dana@example.com" }),
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "Removing dana@example.com…",
    );
    await waitFor(() =>
      expect(
        within(own()).queryByRole("row", { name: /dana@example.com/ }),
      ).toBeNull(),
    );

    // Role changed: held with Saving… beside it, and Remove waits.
    // Earlier tests share the mock's team, so the role chosen is one lee does not hold now.
    const next =
      (screen.getByLabelText("Role of lee@example.com") as HTMLSelectElement)
        .value === "lead"
        ? "viewer"
        : "lead";
    fireEvent.change(screen.getByLabelText("Role of lee@example.com"), {
      target: { value: next },
    });
    const lee = within(own()).getByRole("row", { name: /lee@example.com/ });
    expect(
      within(lee).getByLabelText("Role of lee@example.com"),
    ).toBeDisabled();
    await waitFor(() =>
      expect(within(lee).getByLabelText("Role of lee@example.com")).toHaveValue(
        next,
      ),
    );
    expect(within(lee).getByText("Saving…")).toBeInTheDocument();
    expect(
      within(lee).getByRole("button", { name: "Remove lee@example.com" }),
    ).toBeDisabled();

    await waitFor(() => expect(release).toHaveLength(3));
    release.forEach((r) => r());
    await waitFor(() => expect(screen.queryByText("Saving…")).toBeNull());
    expect(screen.queryByText(/Removing/)).toBeNull();
    expect(screen.getByLabelText("Add people or personas")).toBeEnabled();
    expect(
      within(own()).getByRole("row", { name: /Everyone in editors/ }),
    ).not.toHaveAttribute("aria-busy", "true");
    expect(
      within(own()).queryByRole("row", { name: /dana@example.com/ }),
    ).toBeNull();
    expect(
      sent
        .filter((r) => r.path.includes("/members") && r.method !== "GET")
        .map((r) => r.method),
    ).toEqual(["PUT", "DELETE", "PUT"]);
  });

  it("reads a knowledge page and adds one", async () => {
    const sent = serve();
    signIn("admin@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(
      <ProjectPage
        path="/projects/prj_web/knowledge/kp_web_decisions"
        onNavigate={onNavigate}
      />,
    );
    expect(
      await screen.findByRole("heading", { name: "Decisions" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Logo option C")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Launch checklist" }));
    expect(onNavigate).toHaveBeenCalledWith(
      "/projects/prj_web/knowledge/kp_web_launch",
    );
    fireEvent.click(screen.getByRole("button", { name: "New page" }));
    const dialog = await screen.findByRole("dialog", { name: "New page" });
    fireEvent.change(within(dialog).getByLabelText("Title"), {
      target: { value: "Risks" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add page" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "POST")?.body).toEqual({
        title: "Risks",
        body: "",
      }),
    );
    // Only a title is asked for, then the page opens in the editor (#2991).
    expect(within(dialog).queryByPlaceholderText("Markdown")).toBeNull();
    await waitFor(() =>
      expect(onNavigate).toHaveBeenLastCalledWith(
        expect.stringMatching(/^\/projects\/prj_web\/knowledge\/kp_\w+\/edit$/),
      ),
    );
  });

  it("edits a project page in place", async () => {
    serve();
    signIn("admin@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(
      <ProjectPage
        path="/projects/prj_web/knowledge/kp_web_decisions/edit"
        onNavigate={onNavigate}
      />,
    );
    // The project's tabs stay on screen around the knowledge editor (#2991).
    expect(
      await screen.findByRole("tab", { name: "Knowledge" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(await screen.findByDisplayValue("Decisions")).toBeInTheDocument();
  });

  it("saves details and archives", async () => {
    const sent = serve();
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_report/details" onNavigate={vi.fn()} />,
    );
    const due = await screen.findByLabelText("Due");
    fireEvent.change(due, { target: { value: "2027-01-15" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({
        fields: { fld_due: "2027-01-15" },
      }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Archive" }));
    await waitFor(() =>
      expect(last(sent, "PATCH")?.body).toEqual({ status: "archived" }),
    );
  });

  it("opens the Resources browser at the project's folder", async () => {
    serve();
    signIn("j.martinez@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(
      <ProjectPage
        path="/projects/prj_web/resources"
        onNavigate={onNavigate}
      />,
    );
    // Kept to the project's folder (#2996): no folder tree, no library group in the path.
    const bar = await screen.findByTestId("path-bar");
    expect(screen.getByTestId("file-manager")).toBeInTheDocument();
    expect(
      screen.queryByRole("complementary", { name: "Folders" }),
    ).not.toBeInTheDocument();
    expect(bar).not.toHaveTextContent("Projects");
    expect(
      screen.getByRole("button", { name: "Enclosing folder" }),
    ).toBeDisabled();
    expect(screen.getByText("Linked from elsewhere")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Open in Resources" }));
    expect(onNavigate).toHaveBeenCalledWith("/resources/lib/project%3Aprj_web");
  });

  it("opens a folder of the project's Resources at its own address and walks back to the project", async () => {
    serve();
    signIn("j.martinez@example.com", false);
    const onNavigate = vi.fn();
    renderWithQuery(
      <ProjectPage
        path="/projects/prj_web/resources/designs/logos"
        onNavigate={onNavigate}
      />,
    );
    const bar = await screen.findByTestId("path-bar");
    expect(bar).toHaveTextContent("designs");
    expect(bar).toHaveTextContent("logos");
    fireEvent.click(screen.getByRole("button", { name: "Enclosing folder" }));
    expect(onNavigate).toHaveBeenCalledWith(
      "/projects/prj_web/resources/designs",
    );
  });

  it("lists a linked webhook source's files only when the server names their folder", () => {
    const src = (facts: Record<string, unknown>): ProjectItem => ({
      kind: "webhook_source",
      id: "contact",
      name: "contact",
      facts,
    });
    expect(
      sourceFiles({
        items: {
          webhook_source: [
            src({ files: "/resources/lib/web/webhooks/contact" }),
            src({}),
          ],
        },
      }),
    ).toEqual([
      {
        source: src({ files: "/resources/lib/web/webhooks/contact" }),
        files: "/resources/lib/web/webhooks/contact",
      },
    ]);
  });

  it("shows the brief first, then the work, what it uses, and sub-projects last", async () => {
    serve();
    signIn("j.martinez@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_web" onNavigate={vi.fn()} />,
    );
    const used = await screen.findByRole("heading", {
      name: /Used by this project's work/,
    });
    const brief = screen.getByRole("heading", { name: "Brief" });
    const subs = screen.getByRole("heading", { name: /Sub-projects/ });
    expect(
      brief.compareDocumentPosition(used) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      used.compareDocumentPosition(subs) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    // What the work uses arrives in its own request (#3000).
    expect(await screen.findByText("analytics-db")).toBeInTheDocument();
    expect(
      screen.getAllByText("1 more you cannot open").length,
    ).toBeGreaterThan(0);
  });

  it("reads an empty brief or the unchanged template as unwritten", () => {
    expect(unwritten(undefined)).toBe(true);
    expect(unwritten("  ")).toBe(true);
    expect(
      unwritten(
        "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n",
      ),
    ).toBe(true);
    expect(unwritten("**Goal.** Launch by Feb 15.")).toBe(false);
  });

  it("offers webhook sources to link only to an administrator", () => {
    expect(chipsFor(true).map((c) => c.label)).toContain("Webhook sources");
    expect(chipsFor(false).map((c) => c.label)).not.toContain(
      "Webhook sources",
    );
    expect(chipsFor(false).map((c) => c.label)).toContain("Tables");
  });

  it("says when a project cannot be opened", async () => {
    serve();
    signIn("admin@example.com", false);
    renderWithQuery(
      <ProjectPage path="/projects/prj_missing" onNavigate={vi.fn()} />,
    );
    expect(
      await screen.findByText(
        /no project "prj_missing" that you are on the team of/,
      ),
    ).toBeInTheDocument();
  });
});

describe("ProjectFieldsCard", () => {
  it("adds a choice field through the admin API", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ProjectFieldsCard isReadOnly={false} />);
    await screen.findByText("Billing code");
    fireEvent.click(screen.getByRole("button", { name: "Add field" }));
    fireEvent.change(screen.getByLabelText("Label"), {
      target: { value: "Client" },
    });
    fireEvent.change(screen.getByLabelText("Type"), {
      target: { value: "choice" },
    });
    fireEvent.change(screen.getByLabelText(/Choices/), {
      target: { value: "One, Two" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save field" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "PUT")).toMatchObject({
        path: "/api/v1/admin/project-fields",
        body: { label: "Client", type: "choice", options: ["One", "Two"] },
      }),
    );
    expect(await screen.findByText("One, Two")).toBeInTheDocument();
  });

  it("marks a field to show in lists of sub-projects", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ProjectFieldsCard isReadOnly={false} />);
    await screen.findByText("Billing code");
    fireEvent.click(screen.getByRole("button", { name: "Add field" }));
    fireEvent.change(screen.getByLabelText("Label"), {
      target: { value: "Phase" },
    });
    fireEvent.click(screen.getByLabelText("Show in lists of sub-projects"));
    fireEvent.click(screen.getByRole("button", { name: "Save field" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "PUT")).toMatchObject({
        body: { label: "Phase", show_in_lists: true },
      }),
    );
  });

  it("counts the projects holding each field and always asks before a delete (#3097)", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ProjectFieldsCard isReadOnly={false} />);
    await screen.findByText("Billing code");
    expect(screen.getByRole("columnheader", { name: "Projects" })).toBeInTheDocument();
    const row = screen.getByText("Due").closest("tr") as HTMLElement;
    const uses = Number(within(row).getAllByRole("cell")[4]!.textContent);
    expect(uses).toBeGreaterThanOrEqual(0);

    fireEvent.click(screen.getByRole("button", { name: "Delete Due" }));
    expect(await screen.findByText("Delete Due?")).toBeInTheDocument();
    expect(
      screen.getByText(
        uses === 0
          ? "No project has a value for Due."
          : new RegExp(`^${uses} projects? ha(s|ve) a value for Due\\. Deleting it removes th`),
      ),
    ).toBeInTheDocument();
    expect(sent.some((r) => r.method === "DELETE")).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Delete field" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "DELETE")).toMatchObject({
        path: "/api/v1/admin/project-fields/fld_due",
      }),
    );
  });

  it("says how many projects lose a value, in the singular and plural", () => {
    const f = { id: "f", label: "Region", type: "text" as const, required: false, visibility: "team" as const, options: [], position: 1 };
    expect(usesText({ ...f, uses: 12 })).toBe("12 projects have a value for Region. Deleting it removes those values.");
    expect(usesText({ ...f, uses: 1 })).toBe("1 project has a value for Region. Deleting it removes that value.");
    expect(usesText({ ...f, uses: 0 })).toBe("No project has a value for Region.");
  });

  it("shows no controls read-only", async () => {
    serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ProjectFieldsCard isReadOnly />);
    await screen.findByText("Billing code");
    expect(screen.queryByRole("button", { name: "Add field" })).toBeNull();
  });
});
