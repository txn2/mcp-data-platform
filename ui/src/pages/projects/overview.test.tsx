import { useEffect, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  act,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import {
  useProject,
  type ProjectUses,
  type ProjectView,
} from "@/api/portal/hooks/projects";
import { ProjectOverview } from "./ProjectOverview";
import { inPlaceTarget, readTrail, trailPath } from "./inPlace";
import { briefKey, sectionsKey } from "./overviewPrefs";

// A project's Overview (#3000): what the work uses arrives in its own
// request, the brief shrinks and opens, each section collapses and carries
// its kind's icon, and a link in the brief to a knowledge page, an asset or a
// resource opens in the brief's place.

const BRIEF = [
  "**Goal.** Launch by Feb 15.",
  "",
  "See [Booking flow](/portal/knowledge/pages/kp_flow) and mcp:knowledge_page:kp_rules for pricing.",
  "",
  "The [checkout docs](https://payments.example.com/docs) and the mcp:script:s_sync automation.",
].join("\n");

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
  brief: {
    id: "kp_brief",
    title: "Brief",
    body: BRIEF,
    updated_at: "2026-12-09T00:00:00Z",
    version: 3,
  },
  items: {
    site: [
      {
        kind: "site",
        id: "acme-www",
        name: "acme-www",
        path: "/portal/sites/acme-www",
        facts: { environments: "3" },
      },
    ],
    automation: [
      {
        kind: "automation",
        id: "s_sync",
        name: "nightly-sync",
        path: "/portal/automations/s_sync",
        facts: {},
      },
    ],
  },
};

const PAGES: Record<string, { title: string; body: string }> = {
  kp_flow: {
    title: "Booking flow",
    body: "A visitor picks a date. See [Pricing rules](/portal/knowledge/pages/kp_rules).",
  },
  kp_rules: { title: "Pricing rules", body: "Weekends cost more." },
};

/** The names the server gives the brief's references. */
const NAMES: Record<string, string> = {
  "mcp:knowledge_page:kp_rules": "Pricing rules",
  "mcp:script:s_sync": "nightly-sync",
};

const USES: ProjectUses = {
  unlinked: [
    {
      kind: "connection",
      id: "trino/warehouse",
      name: "warehouse",
      facts: {},
      used_by: [{ kind: "automation", id: "s_sync", name: "nightly-sync" }],
    },
  ],
  hidden: 2,
};

let releaseUses: () => void = () => {};

function serve(uses: ProjectUses = USES, hold = false) {
  const gate = new Promise<void>((resolve) => (releaseUses = resolve));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (url.pathname.endsWith("/projects/prj_web/uses")) {
        if (hold) await gate;
        return new Response(JSON.stringify(uses), { status: 200 });
      }
      if (url.pathname.endsWith("/knowledge-pages/refs/resolve")) {
        const { urns } = JSON.parse(String(init?.body)) as { urns: string[] };
        return new Response(
          JSON.stringify({
            refs: urns.map((urn) => ({
              urn,
              type: urn.split(":")[1],
              label: NAMES[urn] ?? urn,
              exists: true,
              accessible: !!NAMES[urn],
            })),
          }),
          { status: 200 },
        );
      }
      const page = /\/knowledge-pages\/([^/]+)$/.exec(url.pathname);
      if (page && PAGES[page[1]!]) {
        const p = PAGES[page[1]!]!;
        return new Response(
          JSON.stringify({
            id: page[1],
            title: p.title,
            body: p.body,
            tags: [],
            current_version: 6,
            updated_by: "priya@example.com",
            created_at: "",
            updated_at: "2026-12-08T00:00:00Z",
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify({ detail: "not found" }), {
        status: 404,
      });
    }),
  );
}

/** Shell keeps the address as the portal does: each navigation is a history entry, Back is the browser's. */
function Shell({ onNavigate }: { onNavigate: (p: string) => void }) {
  const [location, setLocation] = useState("/projects/prj_web");
  useEffect(() => {
    const onPop = () =>
      setLocation(window.location.pathname + window.location.search);
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const navigate = (path: string) => {
    onNavigate(path);
    if (!path.startsWith("/projects/prj_web")) return;
    window.history.pushState({ appNav: true, from: location }, "", path);
    setLocation(path);
  };
  return (
    <ProjectOverview view={VIEW} location={location} onNavigate={navigate} />
  );
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", "/projects/prj_web");
  signIn("sam@example.com", false);
});
afterEach(() => vi.unstubAllGlobals());

describe("ProjectOverview (#3000)", () => {
  it("shows what the work uses after it arrives, in its own request", async () => {
    serve(USES, true);
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    const busy = await screen.findByText(
      "Working out what this project's work uses…",
    );
    expect(busy.closest("section")).toHaveAttribute("aria-busy", "true");
    expect(screen.getByRole("heading", { name: "Brief" })).toBeInTheDocument();
    await act(async () => releaseUses());
    expect(await screen.findByText("warehouse")).toBeInTheDocument();
    expect(
      within(screen.getByRole("row", { name: /warehouse/ })).getByRole("button", {
        name: "nightly-sync",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("2 more you cannot open")).toBeInTheDocument();
    expect(
      screen.queryByText("Working out what this project's work uses…"),
    ).not.toBeInTheDocument();
  });

  it("shows nothing for uses when the work uses nothing unlinked", async () => {
    serve({ unlinked: [], hidden: 0 });
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    await waitFor(() =>
      expect(
        screen.queryByText("Working out what this project's work uses…"),
      ).not.toBeInTheDocument(),
    );
    expect(
      screen.queryByRole("heading", { name: /Used by this project's work/ }),
    ).not.toBeInTheDocument();
  });

  it("shrinks the brief and keeps it shrunk for the project", async () => {
    serve();
    const first = renderWithQuery(
      <ProjectOverview view={VIEW} onNavigate={vi.fn()} />,
    );
    const less = screen.getByRole("button", { name: "Show less" });
    expect(less).toHaveAttribute("aria-expanded", "true");
    expect(less).toHaveAttribute("aria-controls", "brief-body");
    fireEvent.click(less);
    expect(screen.getByRole("button", { name: "Show all" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    expect(document.getElementById("brief-body")).toHaveClass("max-h-[200px]");
    expect(window.localStorage.getItem(briefKey("prj_web"))).toBe("1");
    first.unmount();

    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect(document.getElementById("brief-body")).not.toHaveClass(
      "max-h-[200px]",
    );
    expect(window.localStorage.getItem(briefKey("prj_web"))).toBeNull();
  });

  it("collapses a section to its header, with its kind's icon, and remembers it for this reader", async () => {
    serve();
    const first = renderWithQuery(
      <ProjectOverview view={VIEW} onNavigate={vi.fn()} />,
    );
    expect(screen.getByTestId("section-icon-site")).toBeInTheDocument();
    expect(screen.getByTestId("section-icon-automation")).toBeInTheDocument();
    const sites = screen.getByRole("region", { name: /Sites/ });
    expect(within(sites).getByText("acme-www")).toBeInTheDocument();
    fireEvent.click(
      within(sites).getByRole("button", { name: "Collapse Sites" }),
    );
    expect(within(sites).queryByText("acme-www")).not.toBeInTheDocument();
    expect(
      within(sites).getByRole("button", { name: "Open Sites" }),
    ).toHaveAttribute("aria-expanded", "false");
    expect(
      JSON.parse(
        window.localStorage.getItem(sectionsKey("sam@example.com", "prj_web"))!,
      ),
    ).toEqual(["Sites"]);
    first.unmount();

    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    expect(
      within(screen.getByRole("region", { name: /Sites/ })).queryByText(
        "acme-www",
      ),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText("nightly-sync", { selector: "button" }),
    ).toBeInTheDocument();

    signIn("priya@example.com", false);
    renderWithQuery(<ProjectOverview view={VIEW} onNavigate={vi.fn()} />);
    expect(
      screen.getAllByRole("button", { name: "Collapse Sites" }),
    ).toHaveLength(1);
  });

  it("opens a knowledge page from the brief in its place, with Back and Brief", async () => {
    serve();
    const onNavigate = vi.fn();
    renderWithQuery(<Shell onNavigate={onNavigate} />);
    fireEvent.click(screen.getByRole("link", { name: "Booking flow" }));
    const opened = await screen.findByRole("region", {
      name: "Opened inside the project",
    });
    expect(
      await within(opened).findByRole("heading", { name: "Booking flow" }),
    ).toBeInTheDocument();
    expect(window.location.search).toBe("?open=knowledge_page%3Akp_flow");
    expect(
      within(opened).getByRole("navigation", { name: "Pages opened" }),
    ).toHaveTextContent("Brief›Booking flow");
    expect(
      screen.queryByRole("heading", { name: "Brief", level: 2 }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("region", { name: /Sites/ })).toBeInTheDocument();

    // A link in the opened page opens the next one, one entry further.
    fireEvent.click(
      within(opened).getByRole("link", { name: "Pricing rules" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Pricing rules" }),
    ).toBeInTheDocument();
    expect(
      readTrail(window.location.pathname + window.location.search),
    ).toEqual([
      { kind: "knowledge_page", id: "kp_flow" },
      { kind: "knowledge_page", id: "kp_rules" },
    ]);

    // Back is the browser's Back: the page before.
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(
      await screen.findByRole("heading", { name: "Booking flow" }),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(
      await screen.findByRole("heading", { name: "Brief" }),
    ).toBeInTheDocument();
    expect(window.location.search).toBe("");
  });

  it("returns home to the brief and opens a reference in place too", async () => {
    serve();
    renderWithQuery(<Shell onNavigate={vi.fn()} />);
    fireEvent.click(await screen.findByRole("link", { name: "Pricing rules" }));
    expect(
      await screen.findByRole("heading", { name: "Pricing rules" }),
    ).toBeInTheDocument();
    // Home is the toolbar's Brief; the trail names the brief too.
    const [home, crumb] = screen.getAllByRole("button", { name: "Brief" });
    expect(crumb!.closest("nav")).toHaveAttribute("aria-label", "Pages opened");
    fireEvent.click(home!);
    expect(
      await screen.findByRole("heading", { name: "Brief" }),
    ).toBeInTheDocument();
    expect(window.location.search).toBe("");
  });

  it("opens a link to another site in a new tab and any other portal page as before", async () => {
    serve();
    const onNavigate = vi.fn();
    renderWithQuery(<Shell onNavigate={onNavigate} />);
    const docs = screen.getByRole("link", { name: "checkout docs" });
    expect(docs).toHaveAttribute("target", "_blank");
    expect(docs).toHaveAttribute("rel", "noopener noreferrer");
    fireEvent.click(await screen.findByRole("link", { name: "nightly-sync" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/s_sync");
    expect(
      screen.queryByRole("region", { name: "Opened inside the project" }),
    ).not.toBeInTheDocument();
  });
});

describe("in-place addresses", () => {
  it("opens knowledge pages, assets and resources in place, and nothing else", () => {
    expect(inPlaceTarget("/knowledge/pages/kp_1")).toEqual({
      kind: "knowledge_page",
      id: "kp_1",
    });
    expect(inPlaceTarget("/portal/assets/a1?x=1")).toEqual({
      kind: "asset",
      id: "a1",
    });
    expect(inPlaceTarget("/portal/projects/prj_1/knowledge/kp_2")).toEqual({
      kind: "knowledge_page",
      id: "kp_2",
    });
    expect(inPlaceTarget("/resources/r%5F1")).toEqual({
      kind: "resource",
      id: "r_1",
    });
    // An id is put into an API path as written: one that could leave its
    // route, or does not decode, is not opened.
    expect(inPlaceTarget("/assets/..%2F..%2Fadmin")).toBeNull();
    expect(inPlaceTarget("/assets/%E0")).toBeNull();
    expect(inPlaceTarget("/assets/..")).toBeNull();
    expect(inPlaceTarget("/resources/lib")).toBeNull();
    expect(inPlaceTarget("/resources/lib/global")).toBeNull();
    expect(inPlaceTarget("/sites/acme-www")).toBeNull();
    expect(inPlaceTarget("/knowledge/pages/kp_1/edit")).toBeNull();
    expect(inPlaceTarget("/projects/prj_1/knowledge/kp_1/edit")).toBeNull();
    expect(inPlaceTarget("/projects/prj_1/team")).toBeNull();
  });

  it("writes and reads the trail on the project's address", () => {
    const trail = [
      { kind: "knowledge_page" as const, id: "kp_1" },
      { kind: "asset" as const, id: "a-1" },
    ];
    const path = trailPath("/projects/prj_web", trail);
    expect(readTrail(path)).toEqual(trail);
    expect(trailPath("/projects/prj_web", [])).toBe("/projects/prj_web");
    expect(readTrail("/projects/prj_web?open=site:acme,asset:")).toEqual([]);
    expect(
      readTrail(
        "/projects/prj_web?open=asset:..%2F..%2Fadmin%2Fusers,asset:a.b",
      ),
    ).toEqual([]);
  });
});

// LiveOverview reads the project as the project page does, so a removal
// changes what the page shows from the query the page reads.
function LiveOverview() {
  const { data } = useProject("prj_web");
  return data ? <ProjectOverview view={data} onNavigate={vi.fn()} /> : null;
}

/** serveUnlink answers the project read and holds each DELETE until released, answering it with status. */
function serveUnlink(status: number) {
  const deletes: string[] = [];
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => (release = resolve));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (init?.method === "DELETE") {
        deletes.push(url.search);
        await gate;
        return status === 204
          ? new Response(null, { status: 204 })
          : new Response(
              JSON.stringify({ detail: "only a Member removes work" }),
              { status },
            );
      }
      if (url.pathname.endsWith("/projects/prj_web/uses"))
        return new Response(JSON.stringify({ unlinked: [], hidden: 0 }), {
          status: 200,
        });
      if (url.pathname.endsWith("/projects/prj_web"))
        return new Response(JSON.stringify(VIEW), { status: 200 });
      return new Response(JSON.stringify({ detail: "not found" }), {
        status: 404,
      });
    }),
  );
  return { deletes, release: () => release() };
}

describe("removing an item from the project", () => {
  it("asks first, and Cancel removes nothing", async () => {
    const server = serveUnlink(204);
    renderWithQuery(<LiveOverview />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Remove nightly-sync from the project",
      }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByText("Remove nightly-sync from Acme website?"),
    ).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(screen.getByText("nightly-sync")).toBeInTheDocument();
    expect(server.deletes).toEqual([]);
  });

  it("takes the row away as soon as it is confirmed, before the server answers", async () => {
    const server = serveUnlink(204);
    renderWithQuery(<LiveOverview />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Remove nightly-sync from the project",
      }),
    );
    fireEvent.click(
      within(await screen.findByRole("dialog")).getByRole("button", {
        name: "Remove",
      }),
    );
    await waitFor(() =>
      expect(screen.queryByText("nightly-sync")).not.toBeInTheDocument(),
    );
    expect(server.deletes).toEqual(["?kind=automation&item=s_sync"]);
    await act(async () => server.release());
  });

  it("puts a refused row back and says why", async () => {
    const server = serveUnlink(403);
    renderWithQuery(<LiveOverview />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Remove nightly-sync from the project",
      }),
    );
    fireEvent.click(
      within(await screen.findByRole("dialog")).getByRole("button", {
        name: "Remove",
      }),
    );
    await waitFor(() =>
      expect(screen.queryByText("nightly-sync")).not.toBeInTheDocument(),
    );
    await act(async () => server.release());
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "nightly-sync was not removed: only a Member removes work",
    );
    expect(screen.getByText("nightly-sync")).toBeInTheDocument();
  });

  it("keeps the site's own dialog, naming the team's access", async () => {
    serveUnlink(204);
    renderWithQuery(<LiveOverview />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Remove acme-www from the project",
      }),
    );
    expect(
      within(await screen.findByRole("dialog")).getByText(
        "Unlink acme-www from Acme website?",
      ),
    ).toBeInTheDocument();
  });
});
