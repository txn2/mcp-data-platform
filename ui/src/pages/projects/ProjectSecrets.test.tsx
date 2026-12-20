import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { ProjectSecret, ProjectSecrets as Secrets, ProjectView } from "@/api/portal/hooks/projects";
import { findCandidates } from "@/api/portal/hooks/linkCandidates";
import { ProjectOverview } from "./ProjectOverview";

// #3158: the stored secrets a project's work uses, on its Overview.

const VIEW = {
  id: "prj_web",
  name: "Acme website",
  description: "",
  status: "active",
  created_by: "dana@example.com",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  role: "member",
  team: { own: [], inherited: [] },
  children: [],
  related: [],
  items: {},
  sub_projects: [{ id: "prj_app", name: "Acme booking app", description: "", status: "active", leads: [], item_count: 1, team_size: 1, sub_projects: 0, updated_at: "2026-12-01T00:00:00Z", attributes: [] }],
} as unknown as ProjectView;

const secret = (name: string, over: Partial<ProjectSecret> = {}): ProjectSecret => ({ name, kind: "value", allow_connections: [], allow_personas: [], reasons: [], ...over });

const PAYMENTS = secret("app/booking/payments-key", {
  application: "booking",
  people: 2,
  updated_at: "2026-12-14T12:00:00Z",
  path: "/portal/applications/booking",
  reasons: [{ why: "stored", text: "Stored by application booking", application: "booking" }],
});
const WAREHOUSE = secret("warehouse-api", {
  updated_by: "sam@example.com",
  updated_at: "2026-10-02T12:00:00Z",
  path: "/portal/admin/secrets/warehouse-api",
  reasons: [
    { why: "sent", text: "Sent by connection warehouse", connection: "warehouse" },
    { why: "variable", text: "Named by KEY in booking/prod", application: "booking", variable: "KEY", environment: "prod" },
  ],
});
const REGISTRAR = secret("registrar-login", { kind: "totp", linked: true, path: "/portal/admin/secrets/registrar-login", reasons: [{ why: "linked", text: "Linked by an administrator" }] });
const GONE = secret("gone-key", { not_stored: true, reasons: [{ why: "sign_in", text: "Client secret of the sign-in for booking/prod", application: "booking", environment: "prod" }] });
const CALENDAR = secret("app/calendar/calendar-key", {
  application: "calendar",
  people: 1,
  reasons: [{ why: "stored", text: "Stored by application calendar", application: "calendar", project: "prj_app", project_name: "Acme booking app" }],
});

const ALL: Secrets = { named: [WAREHOUSE, PAYMENTS, REGISTRAR, GONE], hidden: 0 };

let sent: string[];
function serve(own: Secrets, within_: Secrets = own, refuse = false) {
  sent = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const path = String(input);
      sent.push(`${init?.method ?? "GET"} ${path}`);
      const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200 });
      if (path.endsWith("/secrets?include_sub_projects=true")) return ok(within_);
      if (path.endsWith("/projects/prj_web/secrets")) return ok(own);
      if (path.endsWith("/admin/secrets")) return ok({ secrets: [{ name: "registrar-login", description: "Login for the domain registrar" }, { name: "registrar-spare", description: "Spare registrar login" }] });
      if (init?.method === "DELETE") return refuse ? new Response(JSON.stringify({ detail: "only an administrator does that" }), { status: 403 }) : new Response(null, { status: 204 });
      return new Response(JSON.stringify({ detail: "not found" }), { status: 404 });
    }),
  );
}

const width = (w: number) => Object.defineProperty(window, "innerWidth", { value: w, configurable: true });
beforeEach(() => {
  window.localStorage.clear();
  width(1280);
  signIn("sam@example.com", false);
});
afterEach(() => vi.unstubAllGlobals());

const admin: ProjectView = { ...VIEW, admin: true };
const section = () => screen.findByRole("region", { name: /^Secrets/ });

describe("a project's secrets (#3158)", () => {
  it("names every one to an administrator, with each reason and what it names opening", async () => {
    serve(ALL);
    const nav = vi.fn();
    renderWithQuery(<ProjectOverview view={admin} onNavigate={nav} />);
    const s = await section();
    expect(within(s).getByRole("heading", { name: "Secrets 4" })).toBeInTheDocument();
    const rows = within(s).getAllByRole("row").slice(1);
    expect(rows.map((r) => within(r).getAllByRole("cell").slice(0, 3).map((c) => c.textContent).join(" | "))).toEqual([
      "gone-key | Value | Client secret of the sign-in for booking/prodNot stored",
      "payments-key | Value | Stored by application booking2 people have stored their own",
      "registrar-login | TOTP | Linked by an administrator",
      "warehouse-api | Value | Sent by connection warehouseNamed by KEY in booking/prod",
    ]);
    expect(within(rows[3]!).getByText(/^sam@example.com, Oct 2, 2026$/)).toBeInTheDocument();
    expect(within(rows[0]!).queryByRole("button", { name: "gone-key" })).toBeNull();
    for (const [name, path] of [
      ["warehouse-api", "/admin/secrets/warehouse-api"],
      ["warehouse", "/apis"],
      ["booking", "/applications/booking"],
      ["See in Secrets", "/admin/secrets?project=prj_web"],
    ] as const) {
      fireEvent.click(within(s).getByRole("button", { name }));
      expect(nav).toHaveBeenLastCalledWith(path);
    }
    expect(screen.queryByText(/Nothing is linked yet/)).toBeNull();
  });

  it("removes only the one an administrator linked, and says why when it is refused", async () => {
    serve(ALL, ALL, true);
    renderWithQuery(<ProjectOverview view={admin} onNavigate={vi.fn()} />);
    const s = await section();
    expect(within(s).getAllByRole("button", { name: /from the project$/ })).toHaveLength(1);
    fireEvent.click(within(s).getByRole("button", { name: "Remove registrar-login from the project" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    expect(await within(s).findByRole("alert")).toHaveTextContent("registrar-login was not removed: only an administrator does that");
    expect(sent).toContain("DELETE /api/v1/portal/projects/prj_web/links?kind=secret&item=registrar-login");
  });

  it("shows an application's owner their own and counts the rest", async () => {
    serve({ named: [PAYMENTS], hidden: 4 });
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    expect(within(s).getByRole("heading", { name: "Secrets 5" })).toBeInTheDocument();
    expect(within(s).getByText("4 more this project's work uses")).toBeInTheDocument();
    for (const name of ["See in Secrets", "Link", /^Remove/]) expect(within(s).queryByRole("button", { name })).toBeNull();
  });

  it("tells anyone else how many, and nothing under a search", async () => {
    serve({ named: [], hidden: 5 });
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    expect(within(s).getByText("5 secrets this project's work uses")).toBeInTheDocument();
    expect(within(s).queryByRole("table")).toBeNull();
    fireEvent.change(screen.getByRole("searchbox", { name: "Find in this project" }), { target: { value: "key" } });
    expect(screen.queryByRole("region", { name: /^Secrets/ })).toBeNull();
  });

  it("has no section when the work uses none", async () => {
    serve({ named: [], hidden: 0 });
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    expect(await screen.findByText(/Nothing is linked yet/)).toBeInTheDocument();
    await waitFor(() => expect(sent.some((p) => p.endsWith("/secrets"))).toBe(true));
    expect(screen.queryByRole("region", { name: /^Secrets/ })).toBeNull();
  });

  it("says which sub-project one comes through", async () => {
    serve(ALL, { named: [CALENDAR], hidden: 0 });
    const nav = vi.fn();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={nav} />);
    await section();
    fireEvent.click(screen.getByRole("checkbox", { name: "Include sub-projects" }));
    const through = await screen.findByText(/^Stored by application/);
    expect(through).toHaveTextContent("Stored by application calendar, through Acme booking app");
    expect(screen.getByText("1 person has stored their own")).toBeInTheDocument();
    fireEvent.click(within(through).getByRole("button", { name: "Acme booking app" }));
    expect(nav).toHaveBeenCalledWith("/projects/prj_app");
  });

  it("stacks the rows on a phone", async () => {
    width(390);
    serve(ALL);
    renderWithQuery(<ProjectOverview view={admin} onNavigate={vi.fn()} />);
    const s = await section();
    expect(within(s).queryByRole("table")).toBeNull();
    expect(within(s).getAllByRole("listitem").map((li) => li.textContent)[2]).toBe("registrar-login TOTPLinked by an administratorRemove");
  });

  it("offers secrets to an administrator alone, by name and description, marking the ones here", async () => {
    serve(ALL);
    renderWithQuery(<ProjectOverview view={admin} onNavigate={vi.fn()} />);
    fireEvent.click(within(await section()).getByRole("button", { name: "Link" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("button", { name: "Secrets" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.change(within(dialog).getByRole("searchbox"), { target: { value: "registrar" } });
    expect(await within(dialog).findByRole("button", { name: /registrar-login.*Already in this project/ })).toBeDisabled();
    expect(within(dialog).getByRole("button", { name: /registrar-spare.*Spare registrar login/ })).toBeEnabled();
    sent = [];
    await findCandidates("registrar");
    expect(sent.some((p) => p.endsWith("/admin/secrets"))).toBe(false);
  });
});
