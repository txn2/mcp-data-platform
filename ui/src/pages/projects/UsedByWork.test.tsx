import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { ProjectItem, ProjectKind, ProjectUses, ProjectView } from "@/api/portal/hooks/projects";
import { ProjectOverview } from "./ProjectOverview";
import { matchingUses, typeOf } from "./UsedByWork";

// #3047: what a project's work uses is a table like the sections above it.

const TITLE = "Used by this project's work";

const item = (kind: ProjectKind, id: string, path: string): ProjectItem => ({ kind, id, name: id, path, facts: {} });

const VIEW: ProjectView = {
  id: "prj_web",
  name: "Acme website",
  description: "",
  status: "active",
  created_by: "dana@example.com",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  role: "member",
  attributes: { groups: [], can_write: false, can_manage: false, addable: [] },
  team: { own: [], inherited: [] },
  children: [],
  related: [],
  items: {
    automation: [item("automation", "nightly-sync", "/portal/automations/s_1")],
    application: [item("application", "booking-app", "/portal/applications/app_1")],
    site: [item("site", "acme-www", "/portal/sites/acme-www")],
  },
};

const sync = { kind: "automation" as const, id: "nightly-sync", name: "nightly-sync" };
const www = { kind: "site" as const, id: "acme-www", name: "acme-www" };

const USES: ProjectUses = {
  unlinked: [
    { kind: "webhook_source", id: "contact", name: "Contact requests", path: "/portal/admin/webhooks/contact", facts: {}, used_by: [sync] },
    { kind: "connection", id: "trino/warehouse", name: "warehouse", path: "/portal/apis", facts: { kind: "trino" }, used_by: [sync] },
    { kind: "connection", id: "s3/warehouse", name: "warehouse", facts: { kind: "s3" }, used_by: [www] },
    { kind: "dataset", id: "d1", name: "sales.public.orders", facts: {}, used_by: [sync, www, { kind: "application", id: "other" }] },
  ],
  hidden: 2,
};

function serve(uses: ProjectUses = USES) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) =>
      String(input).endsWith("/uses") ? new Response(JSON.stringify(uses), { status: 200 }) : new Response(JSON.stringify({ detail: "not found" }), { status: 404 }),
    ),
  );
}

beforeEach(() => {
  window.localStorage.clear();
  signIn("sam@example.com", false);
});
afterEach(() => vi.unstubAllGlobals());

/** section is the section once what the work uses has arrived: until then another holds its place. */
const section = async () => {
  await screen.findByRole("button", { name: `Collapse ${TITLE}` });
  return screen.getByRole("region", { name: new RegExp(TITLE) });
};
/** rows is the table's rows as "name | type". */
const rows = (s: HTMLElement) =>
  within(s)
    .getAllByRole("row")
    .slice(1)
    .map((r) => within(r).getAllByRole("cell").slice(0, 2).map((c) => c.textContent).join(" | "));

describe("what the project's work uses (#3047)", () => {
  it("is one table, by type and then name, with a connection's kind beside it", async () => {
    serve();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    expect(await within(s).findByRole("columnheader", { name: /Type/ })).toHaveAttribute("aria-sort", "ascending");
    expect(rows(s)).toEqual(["warehouse | Connection · S3", "warehouse | Connection · Trino", "sales.public.orders | Table", "Contact requests | Webhook source"]);
    expect(within(s).getByRole("heading", { name: `${TITLE} 6` })).toBeInTheDocument();
    expect(within(s).getByText("Read by the work above and not linked to this project.")).toBeInTheDocument();
    expect(within(s).getByText("2 more you cannot open")).toBeInTheDocument();
  });

  it("sorts by the heading chosen, and chosen again the other way", async () => {
    serve();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    fireEvent.click(await within(s).findByRole("button", { name: /^Name/ }));
    expect(rows(s)[0]).toBe("Contact requests | Webhook source");
    fireEvent.click(within(s).getByRole("button", { name: /^Name/ }));
    expect(within(s).getByRole("columnheader", { name: /Name/ })).toHaveAttribute("aria-sort", "descending");
    expect(rows(s)[3]).toBe("Contact requests | Webhook source");
    fireEvent.click(within(s).getByRole("button", { name: /^Used by/ }));
    expect(rows(s)[0]).toBe("warehouse | Connection · S3");
  });

  it("opens a thing used and the work using it, and names no work the reader cannot open", async () => {
    serve();
    const onNavigate = vi.fn();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={onNavigate} />);
    const s = await section();
    const orders = await within(s).findByRole("row", { name: /sales.public.orders/ });
    expect(orders).toHaveTextContent("nightly-sync, acme-www, work you cannot open");
    fireEvent.click(within(orders).getByRole("button", { name: "acme-www" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/sites/acme-www");
    fireEvent.click(within(orders).getByRole("button", { name: "nightly-sync" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/automations/s_1");
    fireEvent.click(within(s).getByRole("button", { name: "Contact requests" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/admin/webhooks/contact");
  });

  it("narrows with Find in this project, and goes when nothing matches", async () => {
    serve();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    await within(s).findByText("Contact requests");
    const find = screen.getByRole("searchbox", { name: "Find in this project" });
    fireEvent.change(find, { target: { value: "trino" } });
    expect(rows(s)).toEqual(["warehouse | Connection · Trino"]);
    expect(within(s).getByRole("heading", { name: `${TITLE} 1` })).toBeInTheDocument();
    // Only the section below matches: the page does not say nothing does.
    expect(screen.queryByText("Nothing in this project matches the search.")).not.toBeInTheDocument();
    fireEvent.change(find, { target: { value: "acme-www" } });
    expect(rows(s)).toEqual(["warehouse | Connection · S3", "sales.public.orders | Table"]);
    fireEvent.change(find, { target: { value: "nothing like it" } });
    expect(screen.queryByRole("region", { name: new RegExp(TITLE) })).not.toBeInTheDocument();
    expect(screen.getByText("Nothing in this project matches the search.")).toBeInTheDocument();
  });

  it("collapses, and stays collapsed beside another section's choice", async () => {
    serve();
    const first = renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    await section();
    fireEvent.click(await screen.findByRole("button", { name: `Collapse ${TITLE}` }));
    fireEvent.click(screen.getByRole("button", { name: "Collapse Sites" }));
    first.unmount();
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    expect(await screen.findByRole("button", { name: `Open ${TITLE}` })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("button", { name: "Open Sites" })).toBeInTheDocument();
    expect(screen.queryByText("sales.public.orders")).not.toBeInTheDocument();
  });

  it("counts what the reader cannot open when there is nothing else", async () => {
    serve({ unlinked: [], hidden: 3 });
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const s = await section();
    expect(await within(s).findByText("3 more you cannot open")).toBeInTheDocument();
    expect(within(s).queryByRole("table")).not.toBeInTheDocument();
  });

  it("calls a connection whose kind is unknown a connection", () => {
    expect(typeOf({ ...USES.unlinked[1]!, facts: {} })).toBe("Connection");
    expect(matchingUses(undefined, "x")).toEqual([]);
  });
});
