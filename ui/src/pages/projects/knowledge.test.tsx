import { useEffect, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { ProjectPage as Page, ProjectRole, ProjectView } from "@/api/portal/hooks/projects";
import { recordVisit } from "@/lib/goBack";
import { ProjectPage } from "./ProjectPage";
import { ancestorsOf, flatPages, pageTree } from "./pageTree";

// A project's Knowledge tab (#3048): everything there is to read beside the
// page being read, and links that open where the reader is.

const at = "2026-12-09T00:00:00Z";
const page = (id: string, title: string, body: string, parent?: string): Page => ({ id, title, body, updated_by: "dana@example.com", updated_at: at, version: 2, ...(parent ? { parent_page_id: parent } : {}) });

const PAGES: Page[] = [
  page("kp_brief", "Brief", "Start with mcp:knowledge_page:kp_pos, the [flow](/portal/knowledge/pages/kp_flow), the [plan](http://localhost:3000/portal/assets/ast_plan), [refunds](/portal/knowledge/pages/kp_ref) and [the automation](/portal/automations/s_sync?run=1). The contract is mcp:asset:ast_secret; see also mcp:knowledge_page:kp_closed and [closed](/portal/knowledge/pages/kp_closed). [Shared](/portal/view/tok) [docs](https://docs.example.com)."),
  page("kp_flow", "Booking flow", "A visitor picks a date."),
  page("kp_pos", "Positioning", "Read [the audience](mcp:knowledge_page:kp_aud) next, and mcp:resource:res_guide."),
  page("kp_aud", "Audience notes", "Returning customers.", "kp_pos"),
  page("kp_deep", "Interview notes", "Verbatim.", "kp_aud"),
];
const LINKED: Page = page("kp_ref", "How refunds work", "Within 14 days.");

const NAMES: Record<string, string> = {
  "mcp:knowledge_page:kp_pos": "Positioning",
  "mcp:knowledge_page:kp_aud": "Audience notes",
  "mcp:resource:res_guide": "brand-guide.pdf",
};

const view = (role: ProjectRole): ProjectView => ({
  id: "prj_web",
  name: "Acme website",
  description: "",
  status: "active",
  created_by: "dana@example.com",
  created_at: at,
  updated_at: at,
  role,
  attributes: { groups: [], can_write: false, can_manage: false, addable: [] },
  team: { own: [], inherited: [] },
  children: [],
  related: [],
  brief: PAGES[0],
  items: { knowledge_page: [{ kind: "knowledge_page", id: "kp_ref", name: "How refunds work", path: "/portal/knowledge/pages/kp_ref", facts: {} }] },
});

let posted: { path: string; body: unknown }[] = [];

/** answer is what the server says to one request, undefined for 404. */
function answer(path: string, method: string, body: unknown, role: ProjectRole): unknown {
  if (path.endsWith("/refs/resolve")) {
    return {
      refs: (body as { urns: string[] }).urns.map((urn) => {
        const closedPage = urn.includes("kp_closed");
        return { urn, type: urn.split(":")[1], label: NAMES[urn] ?? (closedPage ? "kp_closed" : urn), exists: !closedPage, accessible: closedPage || !!NAMES[urn] };
      }),
    };
  }
  if (method === "POST" && path.endsWith("/prj_web/knowledge")) {
    posted.push({ path, body });
    return { id: "kp_new" };
  }
  if (path.endsWith("/projects/prj_web")) return view(role);
  if (path.endsWith("/prj_web/knowledge")) return { pages: PAGES.map(({ body: _b, ...p }) => p) };
  const own = /\/prj_web\/knowledge\/([^/]+)$/.exec(path);
  if (own) return PAGES.find((p) => p.id === own[1]);
  const kp = /\/knowledge-pages\/([^/]+)$/.exec(path);
  const p = kp && [...PAGES, LINKED].find((x) => x.id === kp[1]);
  if (p) return { ...p, tags: [], current_version: p.version, created_at: at };
  if (path.endsWith("/assets/ast_plan")) return { id: "ast_plan", name: "Launch plan", content_type: "text/markdown", owner_email: "dana@example.com", updated_at: at, size_bytes: 10, tags: [] };
  return undefined;
}

function serve(role: ProjectRole = "member") {
  posted = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(String(input), window.location.origin);
      if (url.pathname.endsWith("/assets/ast_plan/content")) return new Response("# Plan", { status: 200 });
      const out = answer(url.pathname, init?.method ?? "GET", typeof init?.body === "string" ? JSON.parse(init.body) : undefined, role);
      return out === undefined ? new Response(JSON.stringify({ detail: "not found" }), { status: 404 }) : new Response(JSON.stringify(out), { status: 200 });
    }),
  );
}

/** Shell keeps the address as the portal does, and says where a navigation out of the project went. */
function Shell({ start, onLeave }: { start: string; onLeave: (p: string) => void }) {
  const [location, setLocation] = useState(start);
  useEffect(() => {
    const onPop = () => setLocation(window.location.pathname + window.location.search);
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const navigate = (path: string) => {
    if (!path.startsWith("/projects/prj_web")) return onLeave(path);
    recordVisit(path, location, "push", () => undefined);
    setLocation(path);
  };
  return <ProjectPage path={location.split("?")[0]!} location={location} onNavigate={navigate} />;
}

const BASE = "/projects/prj_web/knowledge";

function openAt(start = BASE) {
  window.history.replaceState(null, "", start);
  const onLeave = vi.fn();
  return { onLeave, ...renderWithQuery(<Shell start={start} onLeave={onLeave} />) };
}

const list = () => screen.findByRole("navigation", { name: "Project pages" });
const trail = () => screen.getByRole("navigation", { name: "Pages opened" });
const heading = (name: string) => screen.findByRole("heading", { name, level: 2 });

beforeEach(() => signIn("sam@example.com", false));
afterEach(() => vi.unstubAllGlobals());

describe("the Knowledge tab's reader (#3048)", () => {
  it("opens a reference in place two deep, marks it in the list, and Back returns one page at a time", async () => {
    serve();
    openAt();
    fireEvent.click(await screen.findByRole("link", { name: "Positioning" }));
    await heading("Positioning");
    expect(screen.getByRole("tab", { name: "Knowledge" })).toBeInTheDocument();
    expect(within(await list()).getByRole("button", { name: "Positioning" })).toHaveAttribute("aria-current", "page");
    expect(window.location.search).toBe("?open=knowledge_page%3Akp_pos");

    fireEvent.click(await screen.findByRole("link", { name: "Audience notes" }));
    await heading("Audience notes");
    await waitFor(() => expect(trail()).toHaveTextContent("Brief›Positioning›Audience notes"));
    expect(within(await list()).getByRole("button", { name: "Audience notes" })).toHaveAttribute("aria-current", "page");

    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    await heading("Positioning");
    window.history.back();
    await heading("Brief");
    expect(window.location.pathname + window.location.search).toBe(BASE);
  });

  it("opens a link written as a portal address in place, and leaves with a way back for any other portal page", async () => {
    serve();
    const { onLeave } = openAt();
    fireEvent.click(await screen.findByRole("link", { name: "plan" }));
    await heading("Launch plan");
    expect(screen.getByRole("button", { name: "Open in Assets" })).toBeInTheDocument();
    expect(within(await list()).queryByRole("button", { current: "page" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    await heading("Brief");

    fireEvent.click(screen.getByRole("link", { name: "the automation" }));
    expect(onLeave).toHaveBeenCalledWith("/automations/s_sync?run=1");
    // What the server answers itself, and another site, are the browser's.
    const shared = new MouseEvent("click", { bubbles: true, cancelable: true });
    shared.preventDefault = vi.fn();
    screen.getByRole("link", { name: "Shared" }).dispatchEvent(shared);
    expect(shared.preventDefault).not.toHaveBeenCalled();
    expect(screen.getByRole("link", { name: "docs" })).toHaveAttribute("target", "_blank");
    expect(onLeave).toHaveBeenCalledTimes(1);
  });

  it("goes home to the page the reader started from, by its title, and starts a new trail from the list", async () => {
    serve();
    openAt(`${BASE}/kp_pos?open=knowledge_page%3Akp_aud`);
    await heading("Audience notes");
    expect(trail()).toHaveTextContent("Positioning›Audience notes");
    fireEvent.click(within(trail()).getByRole("button", { name: "Positioning" }));
    await heading("Positioning");
    expect(window.location.pathname + window.location.search).toBe(`${BASE}/kp_pos`);

    fireEvent.click(await screen.findByRole("link", { name: "Audience notes" }));
    await heading("Audience notes");
    fireEvent.click(within(await list()).getByRole("button", { name: "Booking flow" }));
    await heading("Booking flow");
    expect(screen.queryByRole("navigation", { name: "Pages opened" })).toBeNull();
  });

  it("names what a body refers to, and says nothing of what the reader cannot open", async () => {
    serve();
    const { container } = openAt();
    await screen.findByRole("link", { name: "Positioning" });
    expect(screen.getAllByText("an item you cannot open")).toHaveLength(2);
    expect(container.textContent).not.toMatch(/mcp:|kp_|ast_/);

    fireEvent.click(screen.getByRole("link", { name: "closed" }));
    expect(await screen.findByText("You cannot open this page, or it no longer exists.", {}, { timeout: 5000 })).toBeInTheDocument();
    expect(trail()).toHaveTextContent("Brief›An item you cannot open");
    expect(screen.queryByRole("button", { name: /^Open in/ })).toBeNull();
    expect(container.textContent).not.toContain("kp_closed");
  });

  it("says a page named by the address cannot be opened, with no id", async () => {
    serve();
    const { container } = openAt(`${BASE}/kp_closed`);
    expect(await screen.findByText("You cannot open this page, or it no longer exists.", {}, { timeout: 5000 })).toBeInTheDocument();
    expect(container.textContent).not.toContain("kp_closed");
  });

  it("lets a Member edit a project page reached through a link and return to it in the trail", async () => {
    serve("member");
    openAt(`${BASE}?open=knowledge_page%3Akp_pos`);
    await heading("Positioning");
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect(await screen.findByDisplayValue("Positioning")).toBeInTheDocument();
    expect(window.location.search).toBe("?open=knowledge_page%3Akp_pos&edit=1");
    fireEvent.click(screen.getAllByRole("button", { name: /Cancel|Back/ })[0]!);
    await heading("Positioning");
    expect(window.location.search).toBe("?open=knowledge_page%3Akp_pos");
    expect(trail()).toHaveTextContent("Brief›Positioning");
  });

  it("offers Edit on a linked page to nobody, and on a project page to no Viewer", async () => {
    serve("viewer");
    const { onLeave } = openAt(`${BASE}?open=knowledge_page%3Akp_pos&edit=1`);
    await heading("Positioning");
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(screen.queryByRole("button", { name: "New page" })).toBeNull();
    fireEvent.click(within(await list()).getByRole("button", { name: "How refunds work" }));
    await heading("How refunds work");
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Open in Knowledge" }));
    expect(onLeave).toHaveBeenCalledWith("/knowledge/pages/kp_ref");
  });
});

describe("the page list (#3048)", () => {
  const titles = async () => within(await list()).getAllByRole("listitem").map((li) => within(li).getAllByRole("button").find((b) => !b.hasAttribute("aria-expanded"))!.textContent);

  it("nests pages, collapses them, and opens the branch of the page being read", async () => {
    serve();
    openAt(`${BASE}/kp_flow`);
    await heading("Booking flow");
    expect(await titles()).toEqual(["Brief", "Booking flow", "Positioning", "Audience notes", "Interview notes", "How refunds work"]);
    fireEvent.click(screen.getByRole("button", { name: "Collapse pages under Positioning" }));
    expect(await titles()).toEqual(["Brief", "Booking flow", "Positioning", "How refunds work"]);
    fireEvent.click(within(await list()).getByRole("button", { name: "Positioning" }));
    fireEvent.click(await screen.findByRole("link", { name: "Audience notes" }));
    await heading("Audience notes");
    expect(await titles()).toContain("Audience notes");
  });

  it("lists linked pages below the project's own and narrows both by title", async () => {
    serve();
    openAt();
    const linked = await screen.findByRole("region", { name: "Linked pages" });
    expect(within(linked).getByRole("button", { name: "How refunds work" })).toBeInTheDocument();
    const find = screen.getByRole("searchbox", { name: "Find a page" });
    fireEvent.change(find, { target: { value: "NOTES" } });
    expect(await titles()).toEqual(["Audience notes", "Interview notes"]);
    expect(screen.queryByRole("region", { name: "Linked pages" })).toBeNull();
    fireEvent.change(find, { target: { value: "refunds" } });
    expect(await titles()).toEqual(["How refunds work"]);
    fireEvent.change(find, { target: { value: "zzz" } });
    expect(screen.getByText("No page matches the search. It looks in titles and descriptions.")).toBeInTheDocument();
  });

  it("places a new page under an existing one", async () => {
    serve();
    openAt();
    await heading("Brief");
    fireEvent.click(screen.getByRole("button", { name: "New page" }));
    const dialog = await screen.findByRole("dialog", { name: "New page" });
    const under = within(dialog).getByRole("combobox", { name: "Under" });
    expect(under).toHaveDisplayValue("No page");
    fireEvent.change(within(dialog).getByLabelText("Title"), { target: { value: "Competitors" } });
    fireEvent.change(under, { target: { value: "kp_pos" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add page" }));
    await waitFor(() => expect(posted.map((p) => p.body)).toEqual([{ title: "Competitors", body: "", parent_page_id: "kp_pos" }]));
    await waitFor(() => expect(window.location.pathname).toBe(`${BASE}/kp_new/edit`));
  });

  it("folds into a button naming the page being read, and folds again once a page is chosen", async () => {
    serve();
    openAt();
    await heading("Brief");
    const fold = screen.getByRole("button", { name: "Pages Brief" });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(fold);
    expect(fold).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(within(await list()).getByRole("button", { name: "Booking flow" }));
    await heading("Booking flow");
    expect(screen.getByRole("button", { name: "Pages Booking flow" })).toHaveAttribute("aria-expanded", "false");
  });

  it("lists every page once, whatever its parent says", () => {
    const odd = [page("a", "A", "", "b"), page("b", "B", "", "a"), page("c", "C", "", "gone"), page("d", "D", "", "d")];
    expect(flatPages(pageTree(odd)).map((x) => x.page.id).sort((x, y) => (x < y ? -1 : 1))).toEqual(["a", "b", "c", "d"]);
    expect(ancestorsOf(odd, "a")).toEqual(["b"]);
    expect(ancestorsOf(PAGES, "kp_deep")).toEqual(["kp_aud", "kp_pos"]);
    expect(ancestorsOf(odd, "missing")).toEqual([]);
  });
});
