import { describe, it, expect, vi, afterEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import type { Site, TeamGrant, TeamGrantList } from "@/api/portal/hooks/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteAccessLine, UnlinkSiteDialog } from "@/pages/projects/ProjectSiteAccess";
import { SiteAccessTab } from "./SiteAccess";
import { TeamGrantDialog, accessLine, reach, teamName } from "./SiteTeams";

// #2910: a site shared with a project's team. The Access tab lists the
// team's grant, the dialog makes one, and the project's Sites section says
// what the team has and asks before an unlink takes it away.

afterEach(() => vi.unstubAllGlobals());

function site(own = true): Site {
  return {
    name: "acme-www",
    environments: [
      { name: "dev", internal_view: false },
      { name: "staging", internal_view: false },
    ],
    domains: [],
    created_at: "2026-11-12T00:00:00Z",
    permissions: { own, manage: true },
  } as unknown as Site;
}

function grant(over: Partial<TeamGrant>): TeamGrant {
  return {
    project_id: "prj_web",
    project_name: "Acme website",
    level: "view",
    environments: ["dev"],
    granted_by: "dan@example.com",
    created_at: "2026-12-10T00:00:00Z",
    people: [],
    personas: [],
    people_count: 4,
    persona_count: 0,
    ...over,
  };
}

interface Call {
  method: string;
  url: string;
  body?: unknown;
}

/** serve answers each route by its path; the team-grants list is teams, or a refusal when null. */
function serve(teams: TeamGrantList | null, extra: Record<string, unknown> = {}) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({ method, url: input, body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined });
      const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });
      if (method === "DELETE") return new Response(null, { status: 204 });
      if (input.endsWith("/team-grants")) return teams ? json(teams) : json({ detail: "you do not manage this site" }, 403);
      if (input.includes("/team-grants/")) return json(grant({}));
      if (input.endsWith("/access")) return json({ owner_email: "dan@example.com", grants: [], personas: [] });
      for (const [k, v] of Object.entries(extra)) if (input.endsWith(k)) return json(v);
      return json({});
    }),
  );
  return calls;
}

describe("the words a team grant is described with", () => {
  it("never names a project the reader cannot see", () => {
    expect(teamName(grant({}))).toBe("Team of Acme website");
    expect(teamName(grant({ project_name: "" }))).toBe("A project's team");
  });
  it("counts the people and says what each can do", () => {
    expect(reach(grant({ people_count: 1 }))).toBe("Reaches 1 person today, each can view");
    expect(reach(grant({ level: "manage", people_count: 6, persona_count: 1 }))).toMatch(/^Reaches 6 people and 1 persona today: Leads and Members named by address manage/);
  });
  it("says what the team has on the project's Sites section", () => {
    expect(accessLine(undefined)).toBe("none for this team");
    expect(accessLine(grant({ level: "manage" }))).toBe("this team can manage");
    expect(accessLine(grant({ environments: ["dev", "staging"] }))).toBe("this team can view dev, staging");
    expect(accessLine(grant({ environments: [] }))).toBe("this team can view every private environment");
  });
});

describe("the Access tab lists team grants (#2910)", () => {
  it("puts a manage grant under Who manages and a view grant under Shared with, and removes one", async () => {
    signIn("dan@example.com", false);
    const calls = serve({
      grants: [
        grant({ level: "manage", environments: [], people_count: 6, people: ["lee@example.com"], personas: ["web-team"] }),
        grant({ project_id: "prj_book", project_name: "", people_count: 4 }),
      ],
      projects: [],
    });
    renderWithQuery(<SiteAccessTab site={site()} />);
    expect(await screen.findByText("Team of Acme website")).toBeInTheDocument();
    expect(screen.getByText("A project's team")).toBeInTheDocument();
    expect(screen.getByText("Reaches 4 people today, each can view")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show the people" }));
    expect(screen.getByTestId("team-people")).toHaveTextContent("lee@example.com");
    expect(screen.getByTestId("team-people")).toHaveTextContent("The web-team persona");
    const removes = screen.getAllByRole("button", { name: "Remove" });
    fireEvent.click(removes[removes.length - 1]!);
    expect(screen.getByRole("dialog", { name: "Remove this project's team from acme-www?" })).toHaveTextContent("It reaches 4 people today.");
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.url.endsWith("/team-grants/prj_book"))).toBe(true));
  });

  it("lets a manager who does not own the site remove a view grant but not a manage grant", async () => {
    signIn("lee@example.com", false);
    serve({ grants: [grant({ level: "manage", environments: [] })], projects: [] });
    renderWithQuery(<SiteAccessTab site={site(false)} />);
    expect(await screen.findByText("Team of Acme website")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();
  });

  it("switches the Share dialog to a project's team", async () => {
    signIn("dan@example.com", false);
    serve({ grants: [], projects: [{ id: "prj_web", name: "Acme website" }] });
    renderWithQuery(<SiteAccessTab site={site()} />);
    fireEvent.click(await screen.findByRole("button", { name: "Share" }));
    fireEvent.click(screen.getByRole("tab", { name: "A project's team" }));
    expect(await screen.findByRole("radio", { name: "Acme website" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("tab", { name: "People or personas" }));
    expect(screen.getByText("People or personas", { selector: "p" })).toBeInTheDocument();
  });
});

describe("the team grant dialog (#2910)", () => {
  it("shares a view of the environments picked with the project's team", async () => {
    signIn("dan@example.com", false);
    const calls = serve({ grants: [grant({ project_id: "prj_book", project_name: "Booking flow" })], projects: [{ id: "prj_web", name: "Acme website" }, { id: "prj_book", name: "Booking flow" }] });
    const onClose = vi.fn();
    renderWithQuery(<TeamGrantDialog site={site()} onClose={onClose} />);
    expect(await screen.findByText("already has view on dev")).toBeInTheDocument();
    expect(screen.getByTestId("team-follows")).toHaveTextContent("Anyone a Lead adds to Acme website's team gets this access");
    fireEvent.click(screen.getByRole("checkbox", { name: "staging" }));
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const put = calls.find((c) => c.method === "PUT")!;
    expect(put.url).toMatch(/\/sites\/acme-www\/team-grants\/prj_web$/);
    expect(put.body).toEqual({ level: "view", environments: ["dev", "staging"] });
  });

  it("sends manage with no environments for the owner", async () => {
    signIn("dan@example.com", false);
    const calls = serve({ grants: [], projects: [{ id: "prj_web", name: "Acme website" }] });
    renderWithQuery(<TeamGrantDialog site={site()} project="prj_web" onClose={() => {}} />);
    await screen.findByRole("radio", { name: "Acme website" });
    fireEvent.click(screen.getByRole("radio", { name: "Can manage" }));
    expect(screen.queryByRole("checkbox", { name: "dev" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() => expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ level: "manage", environments: [] }));
  });

  it("keeps Can manage the owner's to give", async () => {
    signIn("lee@example.com", false);
    serve({ grants: [], projects: [{ id: "prj_web", name: "Acme website" }] });
    renderWithQuery(<TeamGrantDialog site={site(false)} onClose={() => {}} />);
    await screen.findByRole("radio", { name: "Acme website" });
    expect(screen.getByRole("radio", { name: "Can manage" })).toBeDisabled();
    expect(screen.getByTestId("team-manage-why")).toHaveTextContent("Only the owner of the site or an administrator");
  });

  it("says to link the site first when no project the reader sees links it", async () => {
    signIn("dan@example.com", false);
    serve({ grants: [], projects: [] });
    renderWithQuery(<TeamGrantDialog site={site()} onClose={() => {}} />);
    expect(await screen.findByTestId("team-no-project")).toHaveTextContent("Link it from the project's Overview first");
    expect(screen.getByRole("button", { name: "Share" })).toBeDisabled();
  });

  it("shows the server's refusal", async () => {
    signIn("dan@example.com", false);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: string, init?: RequestInit) => {
        if (init?.method === "PUT") return new Response(JSON.stringify({ detail: "the site is not linked to this project" }), { status: 422, headers: { "Content-Type": "application/json" } });
        return new Response(JSON.stringify({ grants: [], projects: [{ id: "prj_web", name: "Acme website" }] }), { status: 200, headers: { "Content-Type": "application/json" } });
      }),
    );
    renderWithQuery(<TeamGrantDialog site={site()} onClose={() => {}} />);
    await screen.findByRole("radio", { name: "Acme website" });
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    expect(await screen.findByText(/not linked to this project/)).toBeInTheDocument();
  });
});

describe("the project's Sites section (#2910)", () => {
  it("says what the team's grant gives", async () => {
    serve({ grants: [grant({ level: "manage", environments: [] })], projects: [{ id: "prj_web", name: "Acme website" }] });
    renderWithQuery(<SiteAccessLine site="acme-www" project="prj_web" />);
    expect(await screen.findByTestId("site-access-acme-www")).toHaveTextContent("Site access: this team can manage");
    expect(screen.queryByRole("button", { name: "Share with the team" })).toBeNull();
  });

  it("offers Share with the team where the team has none", async () => {
    serve({ grants: [], projects: [{ id: "prj_web", name: "Acme website" }] }, { "/sites/acme-www": site() });
    renderWithQuery(<SiteAccessLine site="acme-www" project="prj_web" />);
    expect(await screen.findByTestId("site-access-acme-www")).toHaveTextContent("Site access: none for this team");
    fireEvent.click(screen.getByRole("button", { name: "Share with the team" }));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Share acme-www with a project's team");
  });

  it("shows nothing to someone who does not manage the site", async () => {
    const calls = serve(null);
    const { container } = renderWithQuery(<SiteAccessLine site="acme-www" project="prj_web" />);
    await waitFor(() => expect(calls.length).toBe(1));
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it("says an unlink takes the team's access with it", async () => {
    serve({ grants: [grant({ level: "manage", environments: [], people_count: 6 })], projects: [] });
    const onConfirm = vi.fn();
    renderWithQuery(<UnlinkSiteDialog site="acme-www" project="prj_web" projectName="Acme website" onConfirm={onConfirm} onClose={() => {}} />);
    expect(await screen.findByText(/the 6 people on the team lose the manage and view access/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Unlink and remove access" }));
    expect(onConfirm).toHaveBeenCalled();
  });

  it("asks plainly when the team has no grant on the site", async () => {
    serve(null);
    renderWithQuery(<UnlinkSiteDialog site="acme-www" project="prj_web" projectName="Acme website" onConfirm={() => {}} onClose={() => {}} />);
    expect(await screen.findByRole("button", { name: "Unlink" })).toBeInTheDocument();
  });
});
