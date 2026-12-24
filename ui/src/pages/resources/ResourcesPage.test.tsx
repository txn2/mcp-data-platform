import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { useState, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, cleanup, fireEvent, waitFor, within } from "@testing-library/react";
import { useAuthStore, type UserProfile } from "@/stores/auth";
import { useThemeStore } from "@/stores/theme";

// Every write the file manager makes is a request through the resource client,
// recorded here so a case can say what was sent (#1872).
const fetchJSON = vi.hoisted(() => vi.fn());
const fetchRaw = vi.hoisted(() => vi.fn());
vi.mock("@/api/resources/client", () => ({
  resourceFetch: fetchJSON,
  resourceFetchRaw: fetchRaw,
  BASE_URL: "/api/v1/resources",
}));

vi.mock("@/api/resources/hooks", () => ({
  useResources: vi.fn(() => ({ data: { resources: [], total: 0 }, isLoading: false })),
  useFacets: vi.fn(),
  useFolderLevel: vi.fn(),
  useInfiniteResources: vi.fn(),
  usePeople: vi.fn(),
  useExternalFolders: vi.fn(() => ({ data: undefined })),
  useUploadResource: vi.fn(() => ({ mutateAsync: vi.fn() })),
  useInvalidateResources: vi.fn(() => async () => {}),
  useUpdateResource: vi.fn(() => ({ mutateAsync: vi.fn() })),
  useDeleteResource: vi.fn(() => ({ mutateAsync: vi.fn() })),
}));

// Upload and download links (#2844, #2847): their own module, so a case
// counting the file manager's resource requests counts only those.
const linkApi = vi.hoisted(() => ({ fetchDownloadLink: vi.fn(), links: [] as unknown[] }));
vi.mock("@/api/resources/links", () => ({
  useUploadLinks: () => ({ data: linkApi.links, isLoading: false, error: null }),
  useCreateUploadLink: () => ({ mutate: vi.fn(), isPending: false }),
  useRevokeUploadLink: () => ({ mutate: vi.fn(), isPending: false }),
  fetchDownloadLink: linkApi.fetchDownloadLink,
}));

vi.mock("@/api/admin/hooks", () => ({
  usePersonas: vi.fn(() => ({ data: { personas: [{ name: "analyst" }, { name: "ops" }] } })),
}));

import { useExternalFolders, useFacets, useFolderLevel, useInfiniteResources, usePeople } from "@/api/resources/hooks";
import type { Resource } from "@/api/resources/types";
import { ResourcesPage } from "./ResourcesPage";

function signIn(overrides: Partial<UserProfile> = {}) {
  useAuthStore.setState({
    user: {
      user_id: "sub-me",
      email: "me@example.com",
      roles: ["dp_analyst"],
      is_admin: false,
      persona: "analyst",
      ...overrides,
    },
  });
}

const BASE: Resource = {
  id: "res-1",
  scope: "user",
  scope_id: "sub-me",
  path: "data",
  filename: "orders.csv",
  display_name: "orders.csv",
  description: "Weekly orders.",
  mime_type: "text/csv",
  size_bytes: 2048,
  s3_key: "k",
  uri: "mcp://user/sub-me/data/orders.csv",
  tags: ["orders"],
  uploader_sub: "sub-me",
  uploader_email: "me@example.com",
  created_at: "2026-08-03T10:00:00Z",
  updated_at: "2026-08-17T10:00:00Z",
};

function file(id: string, path: string, name: string, over: Partial<Resource> = {}): Resource {
  return { ...BASE, id, path, filename: name, display_name: name, uri: `mcp://user/sub-me/${path}/${name}`, ...over };
}

/** What the server says one folder's move does (#3570). */
const PLAN = {
  from: "data/weekly",
  to: "drafts/weekly",
  files: 1,
  size_bytes: 2048,
  folders: 1,
  conflicts: [],
  conflict_count: 0,
  sites: { names: [], others: 0 },
  readers_now: "only you, and administrators",
  readers_after: "only you, and administrators",
  moved: [],
};

/** What each top-level folder holds, keyed by the scope a request narrows by. */
let held: Record<string, Resource[]> = {};
/** Folders stored with nothing in them. */
let emptyFolders: Record<string, string[]> = {};
/** The params of every listing request, newest last. */
let listings: Record<string, unknown>[] = [];

function scopeKey(params?: { scope?: string; scope_id?: string }): string {
  return params?.scope === "persona" ? (params.scope_id ?? "") : (params?.scope ?? "");
}

function facetsFor(resources: Resource[], empty: string[]) {
  const counts = new Map<string, number>();
  const add = (path: string, n: number) => {
    const parts = path.split("/");
    for (let i = 1; i <= parts.length; i++) {
      const p = parts.slice(0, i).join("/");
      counts.set(p, (counts.get(p) ?? 0) + n);
    }
  };
  for (const r of resources) add(r.path, 1);
  for (const p of empty) add(p, 0);
  return [...counts].map(([path, count]) => ({ path, count, updated_at: "2026-08-17T10:00:00Z" }));
}

/**
 * levelOf is one level of a whole tree, as the facets route answers a parent
 * (#2837): the folder itself first, then the folders directly inside it, each
 * with how many folders it holds.
 */
function levelOf(tree: { path: string; count: number }[], parent: string) {
  const parentOf = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const subs = new Map<string, number>();
  for (const f of tree) subs.set(parentOf(f.path), (subs.get(parentOf(f.path)) ?? 0) + 1);
  return tree
    .filter((f) => f.path === parent || parentOf(f.path) === parent)
    .map((f) => ({ ...f, subfolders: subs.get(f.path) ?? 0 }))
    .sort((a, b) => (a.path === parent ? -1 : b.path === parent ? 1 : 0));
}

function seed(byScope: Record<string, Resource[]>, empty: Record<string, string[]> = {}) {
  held = byScope;
  emptyFolders = empty;
  vi.mocked(useFacets).mockImplementation(((params?: { scope?: string; scope_id?: string }) => ({
    data: { folders: facetsFor(held[scopeKey(params)] ?? [], emptyFolders[scopeKey(params)] ?? []), tags: [] },
    isLoading: false,
  })) as unknown as typeof useFacets);
  vi.mocked(useFolderLevel).mockImplementation(((params: { scope?: string; scope_id?: string } | undefined, parent: string) => ({
    data: {
      folders: levelOf(facetsFor(held[scopeKey(params)] ?? [], emptyFolders[scopeKey(params)] ?? []), parent),
      tags: [],
    },
    isLoading: false,
  })) as unknown as typeof useFolderLevel);
  vi.mocked(useInfiniteResources).mockImplementation(((params?: Record<string, unknown>, enabled = true) => {
    if (enabled) listings.push(params ?? {});
    // A listing that names no scope reads every top-level folder (#2293).
    const pool = params?.scope ? (held[scopeKey(params as { scope?: string })] ?? []) : Object.values(held).flat();
    const rows = pool.filter((r) => {
      if (params?.q) {
        const under = !params.path || r.path === params.path || r.path.startsWith(`${params.path as string}/`);
        return under && r.display_name.includes(params.q as string);
      }
      if (params?.tag) return r.tags.includes(params.tag as string);
      if (!params?.path) return false;
      return params.direct ? r.path === params.path : r.path.startsWith(params.path as string);
    });
    return {
      data: enabled ? { data: rows, total: rows.length } : undefined,
      isLoading: false,
      hasNextPage: false,
      isFetchingNextPage: false,
      fetchNextPage: vi.fn(),
    };
  }) as unknown as typeof useInfiniteResources);
}

let navigations: string[] = [];

function last<T>(xs: T[]): T | undefined {
  return xs[xs.length - 1];
}

function Shell({ admin, start }: { admin?: boolean; start: string }) {
  const [location, setLocation] = useState(start);
  return (
    <ResourcesPage
      admin={admin}
      location={location}
      onNavigate={(path) => {
        navigations.push(path);
        setLocation(path);
      }}
    />
  );
}

function wrap(children: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

function renderPage(start = "/resources/lib/user/data", admin = false) {
  return render(wrap(<Shell admin={admin} start={start} />));
}

const row = (key: string) => screen.getByTestId(`row-${key}`);
const node = (root: string, path: string) => screen.getByTestId(`tree-node-${root}:${path}`);

beforeEach(() => {
  navigations = [];
  listings = [];
  fetchJSON.mockReset();
  fetchJSON.mockResolvedValue({});
  fetchRaw.mockReset();
  fetchRaw.mockResolvedValue(new Response(null, { status: 204 }));
  vi.mocked(usePeople).mockReturnValue({ data: undefined } as unknown as ReturnType<typeof usePeople>);
  signIn();
  seed({
    user: [
      file("f-orders", "data", "orders.csv", { size_bytes: 2048 }),
      file("f-regions", "data", "regions.csv", { size_bytes: 1024, tags: ["reference"] }),
      file("f-w38", "data/weekly", "w38.csv"),
      file("f-plan", "drafts", "q3-plan.md", { mime_type: "text/markdown" }),
    ],
    global: [file("g-brand", "brand", "badge.png", { scope: "global", scope_id: "" })],
  });
});

afterEach(() => {
  cleanup();
  useAuthStore.setState({ user: null });
  useThemeStore.setState({ theme: "system" });
  try {
    localStorage.clear();
  } catch {
    // no storage in this environment
  }
});

describe("the folder tree", () => {
  it("lists My Resources, Shared with me, Global and each readable persona as top-level folders", () => {
    renderPage();
    const tree = screen.getByRole("tree", { name: "Folders" });
    const tops = within(tree)
      .getAllByRole("treeitem")
      .filter((n) => n.getAttribute("aria-level") === "1")
      .map((n) => n.textContent);
    expect(tops.map((t) => t?.replace(/\d+$/, ""))).toEqual(["My Resources", "Shared with me", "Global", "analyst"]);
  });

  it("highlights the current folder with its ancestors open", () => {
    renderPage("/resources/lib/user/data/weekly");
    expect(node("user", "data/weekly").getAttribute("aria-current")).toBe("location");
    expect(node("user", "data").getAttribute("aria-expanded")).toBe("true");
    expect(node("user", "").getAttribute("aria-expanded")).toBe("true");
  });

  it("opens a folder when a node is clicked and puts it in the address", () => {
    renderPage();
    fireEvent.click(node("user", "drafts"));
    expect(last(navigations)).toBe("/resources/lib/user/drafts");
    expect(node("user", "drafts").getAttribute("aria-current")).toBe("location");
  });

  it("follows the WAI-ARIA tree keys: Right opens, Left closes, Enter opens the folder", () => {
    renderPage("/resources/lib/global/brand");
    const g = node("global", "");
    act(() => g.focus());
    fireEvent.keyDown(g, { key: "ArrowLeft" });
    expect(node("global", "").getAttribute("aria-expanded")).toBe("false");
    fireEvent.keyDown(node("global", ""), { key: "ArrowRight" });
    expect(node("global", "").getAttribute("aria-expanded")).toBe("true");
    fireEvent.keyDown(node("global", ""), { key: "ArrowUp" });
    expect(document.activeElement?.textContent).toContain("Shared with me");
    fireEvent.keyDown(document.activeElement!, { key: "ArrowUp" });
    expect(document.activeElement?.textContent).toContain("My Resources");
    fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    expect(last(navigations)).toBe("/resources");
  });

  it("opens a link to the retired All view on the caller's own folder", () => {
    renderPage("/resources/lib/all");
    expect(node("user", "").getAttribute("aria-current")).toBe("location");
  });

  it("gives an administrator a People folder, one folder per person, read when opened", () => {
    signIn({ is_admin: true });
    vi.mocked(usePeople).mockImplementation(((enabled: boolean) => ({
      data: enabled
        ? { people: [{ scope_id: "sub-other", email: "other@example.com", count: 3 }, { scope_id: "sub-me", email: "me@example.com", count: 4 }] }
        : undefined,
    })) as unknown as typeof usePeople);
    renderPage("/admin/resources", true);
    fireEvent.click(screen.getByTestId("tree-people"));
    // The caller's own files are My Resources, not a person under People.
    expect(screen.queryByTestId("tree-node-person:sub-me:")).toBeNull();
    fireEvent.click(node("person:sub-other", ""));
    expect(last(navigations)).toBe("/admin/resources/lib/person%3Asub-other");
    expect(screen.getByTestId("path-bar").textContent).toContain("People");
  });

  it("gives nobody else a People folder", () => {
    renderPage();
    expect(screen.queryByTestId("tree-people")).toBeNull();
  });
});

// External files (#2290): a persona at view or manage gets a folder of every
// external person's own folder, named for them and their persona; at view it
// writes nothing there, at manage it does; at none there is no such folder.
describe("External files", () => {
  const folders = {
    folders: [{ scope_id: "sub-dana", email: "dana@client-a.example.com", name: "Dana Reyes", persona: "client-a", persona_display_name: "Client A" }],
    manage: false,
  };
  beforeEach(() => {
    vi.mocked(useExternalFolders).mockImplementation(((enabled: boolean) => ({
      data: enabled ? folders : undefined,
    })) as unknown as typeof useExternalFolders);
  });

  it("lists each external person's folder and opens it", () => {
    signIn({ portal: { external_files: "view" } });
    renderPage();
    fireEvent.click(screen.getByTestId("tree-external-files"));
    fireEvent.click(node("external:sub-dana", ""));
    expect(last(navigations)).toBe("/resources/lib/external%3Asub-dana");
  });

  it("writes nothing there at view, and writes at manage", () => {
    signIn({ portal: { external_files: "view" } });
    renderPage("/resources/lib/external%3Asub-dana");
    expect(screen.getByTestId("path-bar").textContent).toContain("External files");
    expect(screen.getByTestId("path-bar").textContent).toContain("Dana Reyes (Client A)");
    expect(screen.queryByRole("button", { name: /upload/i })).toBeNull();
    cleanup();
    signIn({ portal: { external_files: "manage" } });
    renderPage("/resources/lib/external%3Asub-dana");
    expect(screen.getAllByRole("button", { name: /upload/i }).length).toBeGreaterThan(0);
  });

  it("has no such folder at none", () => {
    renderPage();
    expect(screen.queryByTestId("tree-external-files")).toBeNull();
  });
});

describe("one listing of the folder in view", () => {
  it("lists folders first, then files, in one table", () => {
    renderPage();
    const keys = within(screen.getByTestId("listing"))
      .getAllByRole("row")
      .map((r) => r.getAttribute("data-key"))
      .filter(Boolean);
    expect(keys).toEqual(["d:data/weekly", "f-orders", "f-regions"]);
  });

  it("asks for this level's own files only", () => {
    renderPage();
    expect(last(listings)).toMatchObject({ scope: "user", path: "data", direct: true, sort: "name" });
  });

  it("sorts on the server when a header is clicked, and toggles the direction", () => {
    renderPage();
    fireEvent.click(screen.getByTestId("sort-size"));
    expect(last(navigations)).toBe("/resources/lib/user/data?sort=size_desc");
    expect(last(listings)).toMatchObject({ sort: "size_desc" });
    fireEvent.click(screen.getByTestId("sort-size"));
    expect(last(navigations)).toBe("/resources/lib/user/data?sort=size");
    fireEvent.click(screen.getByTestId("sort-name"));
    expect(last(navigations)).toBe("/resources/lib/user/data");
  });

  it("shows the same entries as tiles", () => {
    renderPage();
    fireEvent.click(screen.getByRole("button", { name: "Tile view" }));
    expect(screen.getByTestId("tile-d:data/weekly")).toBeTruthy();
    expect(screen.getByTestId("tile-f-orders")).toBeTruthy();
    expect(screen.getByTestId("tile-f-regions")).toBeTruthy();
  });

  it("draws a folder and a file as the same row, not a card", () => {
    renderPage();
    expect(row("d:data/weekly").tagName).toBe("TR");
    expect(row("f-orders").tagName).toBe("TR");
  });

  it("counts what this level holds on the status line", () => {
    renderPage();
    expect(screen.getByTestId("status-line").textContent).toContain("1 folder, 2 files");
  });

  it("lists a stored empty folder, and says so inside it", () => {
    seed({ user: held.user! }, { user: ["archive"] });
    renderPage("/resources/lib/user");
    expect(row("d:archive")).toBeTruthy();
    fireEvent.click(row("d:archive"));
    expect(screen.getByTestId("resources-empty").textContent).toContain("This folder is empty");
    expect(screen.getByTestId("resources-empty").textContent).toContain("/My Resources/archive");
  });
});

describe("selection and the preview pane", () => {
  it("previews a clicked file without leaving the page", () => {
    renderPage();
    fireEvent.click(row("f-orders"));
    expect(navigations).toEqual([]);
    const pane = screen.getByTestId("preview-file");
    expect(pane.textContent).toContain("orders.csv");
    expect(pane.textContent).toContain("/My Resources/data");
    expect(pane.textContent).toContain("mcp://user/sub-me/data/orders.csv");
    expect(pane.textContent).toContain("me@example.com");
  });

  it("copies a download link of either kind from the pane's Copy link (#2847)", async () => {
    linkApi.fetchDownloadLink.mockResolvedValue({ url: "https://p/dl/tok/orders.csv", expires: "6h", expires_at: "" });
    Object.assign(navigator, { clipboard: { writeText: vi.fn(() => Promise.resolve()) } });
    renderPage();
    fireEvent.click(row("f-orders"));
    const pane = screen.getByTestId("preview-file");
    fireEvent.keyDown(within(pane).getByRole("button", { name: "Copy link" }), { key: "Enter" });
    expect(screen.getByRole("menuitem", { name: "Single download" })).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: "For 6 hours" }));
    await waitFor(() => expect(linkApi.fetchDownloadLink).toHaveBeenCalledWith("f-orders", "6h"));
    expect(await screen.findByText("Copied a link that works for 6 hours")).toBeTruthy();
  });

  it("opens a folder on click", () => {
    renderPage();
    fireEvent.click(row("d:data/weekly"));
    expect(last(navigations)).toBe("/resources/lib/user/data/weekly");
  });

  it("opens a file on double-click, leaving the view in the entry it leaves", () => {
    renderPage();
    fireEvent.doubleClick(row("f-orders"));
    expect(navigations.slice(-2)).toEqual(["/resources/lib/user/data", "/resources/f-orders"]);
  });

  it("selects a range on Shift-click and toggles on Cmd/Ctrl-click", () => {
    renderPage();
    fireEvent.click(row("d:data/weekly"), { metaKey: true });
    fireEvent.click(row("f-regions"), { shiftKey: true });
    expect(screen.getByTestId("selection-bar").textContent).toContain("3 selected");
    fireEvent.click(row("f-orders"), { ctrlKey: true });
    expect(screen.getByTestId("selection-bar").textContent).toContain("2 selected");
  });

  it("shows the count, the total size and the bulk actions for several files", () => {
    renderPage();
    fireEvent.click(row("f-orders"));
    fireEvent.click(row("f-regions"), { shiftKey: true });
    const pane = screen.getByTestId("preview-many");
    expect(pane.textContent).toContain("2 items selected");
    expect(pane.textContent).toContain("3 KB");
    expect(within(pane).getByRole("button", { name: "Move to..." })).toBeTruthy();
    expect(screen.getByTestId("status-line").textContent).toContain("2 selected");
  });

  it("describes the folder in view when nothing is selected", () => {
    renderPage();
    expect(screen.getByTestId("preview-none").textContent).toContain("3 files in this folder");
  });
});

describe("acting on a selection", () => {
  it("moves each selected file into the folder picked, one request each", async () => {
    renderPage();
    fireEvent.click(row("f-orders"));
    fireEvent.click(row("f-regions"), { shiftKey: true });
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Move to..." }));
    fireEvent.click(within(screen.getByTestId("move-picker")).getByRole("option", { name: "drafts" }));
    expect(screen.getByTestId("move-destination").textContent).toBe("Destination: /My Resources/drafts");
    fireEvent.click(screen.getByRole("button", { name: "Move here" }));
    await waitFor(() => expect(fetchJSON).toHaveBeenCalledTimes(2));
    expect(fetchJSON).toHaveBeenCalledWith("/f-orders", { method: "PATCH", body: JSON.stringify({ path: "drafts" }) });
    expect(fetchJSON).toHaveBeenCalledWith("/f-regions", { method: "PATCH", body: JSON.stringify({ path: "drafts" }) });
  });

  it("reports a refused file beside the ones that moved", async () => {
    fetchJSON.mockImplementation(async (path: string) => {
      if (path === "/f-regions") throw new Error("regions.csv already answers there");
      return {};
    });
    renderPage();
    fireEvent.click(row("f-orders"));
    fireEvent.click(row("f-regions"), { shiftKey: true });
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Move to..." }));
    fireEvent.click(within(screen.getByTestId("move-picker")).getByRole("option", { name: "drafts" }));
    fireEvent.click(screen.getByRole("button", { name: "Move here" }));
    const report = await screen.findByTestId("action-report");
    expect(report.textContent).toContain("1 of 2 done, 1 refused");
    expect(report.textContent).toContain("regions.csv already answers there");
  });

  it("moves a selected folder in one request that carries its subtree", async () => {
    renderPage();
    fireEvent.click(row("d:data/weekly"), { metaKey: true });
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Move to..." }));
    // A folder cannot go inside itself, so its own subtree is not offered.
    expect(within(screen.getByTestId("move-picker")).queryByRole("option", { name: "weekly" })).toBeNull();
    fetchJSON.mockImplementation(async (path: string) => (path === "/folders/move" ? PLAN : {}));
    fireEvent.click(within(screen.getByTestId("move-picker")).getByRole("option", { name: "drafts" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Move folder" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Move folder" }));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/folders/move", {
        method: "POST",
        body: JSON.stringify({ scope: "user", scope_id: "sub-me", from: "data/weekly", to: "drafts/weekly" }),
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByText("Moved 1 file to /My Resources/drafts/weekly")).toBeInTheDocument();
  });

  // #3570: a folder a site serves is refused until somebody confirms it, so a
  // rename and a drop open the dialog that asks, at the place they named.
  it("asks before renaming a folder a site serves", async () => {
    const served = { ...PLAN, sites: { names: ["docs"], others: 1 }, confirm: "c1" };
    fetchJSON.mockImplementation(async (path: string, init?: RequestInit) => {
      if (path !== "/folders/move") return {};
      const body = JSON.parse(String(init?.body)) as { dry_run?: boolean; confirm?: string };
      if (body.dry_run || body.confirm === "c1") return served;
      throw Object.assign(new Error("served by a site"), { body: { plan: served } });
    });
    renderPage();
    fireEvent.contextMenu(row("d:data/weekly"));
    fireEvent.click(screen.getByRole("menuitem", { name: /Rename/ }));
    fireEvent.change(screen.getByTestId("name-field"), { target: { value: "monthly" } });
    fireEvent.keyDown(screen.getByTestId("name-field"), { key: "Enter" });
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByLabelText("Folder name")).toHaveValue("monthly");
    expect((await within(dialog).findByTestId("move-sites")).textContent).toContain("the site docs and 1 site you cannot open");
    expect(within(dialog).getByRole("button", { name: "Move folder" })).toBeDisabled();
    fireEvent.click(within(dialog).getByLabelText("Move it anyway"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Move folder" }));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/folders/move", {
        method: "POST",
        body: JSON.stringify({ scope: "user", scope_id: "sub-me", from: "data/weekly", to: "data/monthly", confirm: "c1" }),
      }),
    );
  });

  it("adds tags to every selected file, keeping the ones it carries", async () => {
    renderPage();
    fireEvent.click(row("f-regions"));
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Tag..." }));
    fireEvent.change(screen.getByLabelText(/Tags to add/), { target: { value: "q3" } });
    fireEvent.click(screen.getByRole("button", { name: "Add tags" }));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/f-regions", {
        method: "PATCH",
        body: JSON.stringify({ tags: ["reference", "q3"] }),
      }),
    );
  });

  it("deletes a folder's files one at a time, then the folder", async () => {
    fetchJSON.mockImplementation(async (path: string) => {
      if (path.startsWith("?")) return { resources: [file("f-w38", "data/weekly", "w38.csv")], total: 1 };
      return {};
    });
    renderPage();
    fireEvent.click(row("d:data/weekly"), { metaKey: true });
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Delete" }));
    expect((await screen.findByTestId("delete-names")).textContent).toContain("weekly/, w38.csv");
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(fetchRaw).toHaveBeenCalledTimes(2));
    expect(fetchRaw.mock.calls[0]![0]).toBe("/f-w38");
    expect(fetchRaw.mock.calls[1]![0]).toBe("/folders");
    expect(JSON.parse(fetchRaw.mock.calls[1]![1].body as string)).toEqual({
      scope: "user",
      scope_id: "sub-me",
      path: "data/weekly",
    });
  });
});

describe("deleting a folder, while its files are counted (#1887)", () => {
  /** A listing that answers only when the case says so. */
  function heldListing() {
    const pending: { resolve: (v: unknown) => void; reject: (e: unknown) => void }[] = [];
    fetchJSON.mockImplementation((path: string) => {
      if (!path.startsWith("?")) return Promise.resolve({});
      return new Promise((resolve, reject) => pending.push({ resolve, reject }));
    });
    return pending;
  }

  function deleteWeekly() {
    renderPage();
    fireEvent.click(row("d:data/weekly"), { metaKey: true });
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Delete" }));
  }

  const confirm = () => within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" });

  it("opens at once, naming the folder, and holds the confirm until the count is in", async () => {
    const pending = heldListing();
    deleteWeekly();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByTestId("delete-counting").textContent).toContain("Counting files");
    expect(within(dialog).getByTestId("delete-names").textContent).toContain("weekly/");
    expect(confirm()).toBeDisabled();

    await act(async () => pending[0]!.resolve({ resources: [file("f-w38", "data/weekly", "w38.csv")], total: 1 }));
    expect(screen.queryByTestId("delete-counting")).toBeNull();
    expect(screen.getByTestId("delete-names").textContent).toContain("weekly/, w38.csv");
    expect(confirm()).toBeEnabled();
  });

  it("starts one count however often Delete is asked for while it runs", () => {
    heldListing();
    deleteWeekly();
    fireEvent.keyDown(screen.getByTestId("listing"), { key: "Backspace", metaKey: true });
    // The page behind an open dialog is out of use, so its button is asked for by its own bar.
    fireEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Delete", hidden: true }));
    expect(fetchJSON.mock.calls.filter(([path]) => (path as string).startsWith("?"))).toHaveLength(1);
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
  });

  it("shows a failed count inside the dialog, and Try again counts again", async () => {
    const pending = heldListing();
    deleteWeekly();
    await act(async () => pending[0]!.reject(new Error("the listing timed out")));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByTestId("delete-count-error").textContent).toContain("the listing timed out");
    expect(confirm()).toBeDisabled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Try again" }));
    expect(within(dialog).getByTestId("delete-counting")).toBeTruthy();
    await act(async () => pending[1]!.resolve({ resources: [file("f-w38", "data/weekly", "w38.csv")], total: 1 }));
    expect(screen.queryByTestId("delete-count-error")).toBeNull();
    expect(confirm()).toBeEnabled();
  });
});

describe("dragging rows", () => {
  function drag(fromKey: string, onto: HTMLElement) {
    const types: string[] = [];
    const data: Record<string, string> = {};
    const dataTransfer = {
      types,
      setData: (t: string, v: string) => {
        types.push(t);
        data[t] = v;
      },
      getData: (t: string) => data[t] ?? "",
      effectAllowed: "",
    };
    fireEvent.dragStart(row(fromKey), { dataTransfer });
    fireEvent.dragOver(onto, { dataTransfer });
    fireEvent.drop(onto, { dataTransfer });
  }

  it("moves a row dropped on a folder row, and Undo puts it back", async () => {
    renderPage();
    drag("f-orders", row("d:data/weekly"));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/f-orders", { method: "PATCH", body: JSON.stringify({ path: "data/weekly" }) }),
    );
    const toast = await screen.findByTestId("toast");
    expect(toast.textContent).toContain("Moved 1 item to /My Resources/data/weekly");
    fireEvent.click(within(toast).getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenLastCalledWith("/f-orders", { method: "PATCH", body: JSON.stringify({ path: "data" }) }),
    );
  });

  it("moves a row dropped on a tree node or a path segment", async () => {
    renderPage("/resources/lib/user/data/weekly");
    drag("f-w38", screen.getByTestId("crumb-data"));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/f-w38", { method: "PATCH", body: JSON.stringify({ path: "data" }) }),
    );
    drag("f-w38", node("user", "drafts"));
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/f-w38", { method: "PATCH", body: JSON.stringify({ path: "drafts" }) }),
    );
  });
});

describe("the context menu, inline rename and the keyboard", () => {
  it("offers Open, Rename, Move, Tag, Add to project, Copy URI, Copy link and Delete on a row", () => {
    renderPage();
    fireEvent.contextMenu(row("f-orders"));
    const items = within(screen.getByTestId("context-menu"))
      .getAllByRole("menuitem")
      .map((b) => b.textContent?.replace(/(Enter|F2|⌘⌫)$/, ""));
    expect(items).toEqual(["Open", "Rename", "Move to...", "Tag...", "Add to project...", "Copy URI", "Copy link", "Delete"]);
  });

  it("copies a single-download link from a row's Copy link (#2847)", async () => {
    linkApi.fetchDownloadLink.mockResolvedValueOnce({ url: "https://p/dl/tok/orders.csv", expires: "single_download", expires_at: "" });
    const writeText = vi.fn(() => Promise.resolve());
    Object.assign(navigator, { clipboard: { writeText } });
    renderPage();
    fireEvent.contextMenu(row("f-orders"));
    fireEvent.click(within(screen.getByTestId("context-menu")).getByRole("menuitem", { name: "Copy link" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("https://p/dl/tok/orders.csv"));
    expect(linkApi.fetchDownloadLink).toHaveBeenCalledWith("f-orders", "single_download");
    expect(await screen.findByText("Copied a link for a single download")).toBeTruthy();
  });

  it("says when a download link could not be made", async () => {
    linkApi.fetchDownloadLink.mockRejectedValueOnce(new Error("this deployment cannot give out download links"));
    renderPage();
    fireEvent.contextMenu(row("f-orders"));
    fireEvent.click(within(screen.getByTestId("context-menu")).getByRole("menuitem", { name: "Copy link" }));
    expect(await screen.findByText("The link couldn't be made: this deployment cannot give out download links")).toBeTruthy();
  });

  it("offers New folder, Upload here and Upload link here on empty space", () => {
    renderPage();
    fireEvent.contextMenu(screen.getByTestId("listing").parentElement!);
    const items = within(screen.getByTestId("context-menu")).getAllByRole("menuitem").map((b) => b.textContent);
    expect(items).toEqual(["New folder", "Upload here", "Upload link here..."]);
    fireEvent.click(within(screen.getByTestId("context-menu")).getByRole("menuitem", { name: "Upload link here..." }));
    expect(screen.getByRole("heading", { name: "New upload link" })).toBeTruthy();
  });

  it("renames a file inline on F2", async () => {
    renderPage();
    fireEvent.click(row("f-orders"));
    fireEvent.keyDown(row("f-orders"), { key: "F2" });
    const field = screen.getByTestId("name-field");
    fireEvent.change(field, { target: { value: "orders-2026.csv" } });
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/f-orders", {
        method: "PATCH",
        body: JSON.stringify({ display_name: "orders-2026.csv" }),
      }),
    );
  });

  it("renames a folder by moving its subtree", async () => {
    renderPage();
    fireEvent.contextMenu(row("d:data/weekly"));
    fireEvent.click(screen.getByRole("menuitem", { name: /Rename/ }));
    const field = screen.getByTestId("name-field");
    // #3544: a rename follows the same rule as a new folder.
    fireEvent.change(field, { target: { value: "Monthly" } });
    expect(screen.getByText("monthly")).toBeInTheDocument();
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() =>
      expect(fetchJSON).toHaveBeenCalledWith("/folders/move", {
        method: "POST",
        body: JSON.stringify({ scope: "user", scope_id: "sub-me", from: "data/weekly", to: "data/monthly" }),
      }),
    );
  });

  it("creates a folder inline, stored even with nothing in it", async () => {
    renderPage();
    fireEvent.click(screen.getByRole("button", { name: "New folder" }));
    const field = screen.getByTestId("name-field");
    expect((field as HTMLInputElement).value).toBe("new-folder");
    expect(screen.getByText("Lowercase letters, digits and hyphens, up to 31 characters.")).toBeInTheDocument();
    // #3544: nothing usable stays in the field with the reason; capitals and
    // spaces show the name that will be saved, and that name is what is sent.
    fireEvent.change(field, { target: { value: "!!!" } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(screen.getByRole("alert")).toHaveTextContent("Use at least one letter or digit, such as spring-photos.");
    expect(fetchRaw).not.toHaveBeenCalled();
    fireEvent.change(field, { target: { value: "Archive 2027" } });
    expect(screen.getByText("archive-2027")).toBeInTheDocument();
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() => expect(fetchRaw).toHaveBeenCalled());
    expect(fetchRaw.mock.calls[0]![0]).toBe("/folders");
    expect(fetchRaw.mock.calls[0]![1].method).toBe("POST");
    expect(JSON.parse(fetchRaw.mock.calls[0]![1].body as string)).toEqual({
      scope: "user",
      scope_id: "sub-me",
      path: "data/archive-2027",
    });
  });

  it("moves with Up/Down, extends with Shift, opens with Enter and goes up with Backspace", () => {
    renderPage();
    const listing = screen.getByTestId("listing").parentElement!;
    fireEvent.keyDown(listing, { key: "ArrowDown" });
    expect(row("d:data/weekly").getAttribute("aria-selected")).toBe("true");
    fireEvent.keyDown(listing, { key: "ArrowDown" });
    fireEvent.keyDown(listing, { key: "ArrowDown", shiftKey: true });
    expect(row("f-orders").getAttribute("aria-selected")).toBe("true");
    expect(row("f-regions").getAttribute("aria-selected")).toBe("true");
    fireEvent.keyDown(listing, { key: "Escape" });
    expect(screen.queryByTestId("selection-bar")).toBeNull();
    fireEvent.keyDown(listing, { key: "a", metaKey: true });
    expect(screen.getByTestId("selection-bar").textContent).toContain("3 selected");
    fireEvent.keyDown(listing, { key: "Backspace" });
    // My Resources at its root is the page's own plain address.
    expect(last(navigations)).toBe("/resources");
  });

  it("steps Back and Forward through the places visited", () => {
    renderPage();
    fireEvent.click(row("d:data/weekly"));
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(last(navigations)).toBe("/resources/lib/user/data");
    fireEvent.click(screen.getByRole("button", { name: "Forward" }));
    expect(last(navigations)).toBe("/resources/lib/user/data/weekly");
    fireEvent.click(screen.getByRole("button", { name: "Enclosing folder" }));
    expect(last(navigations)).toBe("/resources/lib/user/data");
  });
});

describe("search", () => {
  it("searches every top-level folder from inside a folder, each hit with its location (#2293)", async () => {
    seed({ ...held, global: [...held.global!, file("g-plan", "plans", "plan-2026.pdf", { scope: "global", scope_id: "" })] });
    vi.useFakeTimers();
    try {
      renderPage("/resources/lib/user/data/weekly");
      fireEvent.change(screen.getByLabelText("Search"), { target: { value: "plan" } });
      await act(async () => {
        vi.advanceTimersByTime(400);
      });
    } finally {
      vi.useRealTimers();
    }
    const asked = last(listings)!;
    expect(asked).toMatchObject({ q: "plan", direct: false });
    expect(asked.scope).toBeUndefined();
    expect(asked.path).toBeUndefined();
    expect(screen.getByTestId("search-note").textContent).toContain("Searching every folder you can open");
    expect(row("f-plan").textContent).toContain("/My Resources/drafts");
    expect(row("g-plan").textContent).toContain("/Global/plans");
    expect((screen.getByTestId("search-within") as HTMLInputElement).checked).toBe(false);
  });

  it("narrows a search to the open folder and beneath it when This folder only is on", () => {
    renderPage("/resources/lib/user/drafts?q=plan");
    fireEvent.click(screen.getByLabelText("This folder only"));
    expect(last(navigations)).toBe("/resources/lib/user/drafts?q=plan&within=1");
    expect(last(listings)).toMatchObject({ scope: "user", path: "drafts", q: "plan", direct: false });
    expect(screen.getByTestId("search-note").textContent).toContain("Searching /My Resources/drafts and the folders in it");
    expect(row("f-plan")).toBeTruthy();
  });

  it("finds a Global file from My Resources and shows it in its own folder", () => {
    seed({ ...held, global: [file("g-plan", "plans", "plan-2026.pdf", { scope: "global", scope_id: "" })] });
    renderPage("/resources?q=plan");
    fireEvent.click(within(row("g-plan")).getByRole("button", { name: "Show in folder" }));
    expect(last(navigations)).toBe("/resources/lib/global/plans");
  });

  it("lists a search's hits from Shared with me", () => {
    renderPage("/resources/lib/shared-with-me?q=plan");
    expect(row("f-plan").textContent).toContain("/My Resources/drafts");
  });

  it("reveals a hit in its folder with the hit selected", () => {
    renderPage("/resources/lib/user/data?q=plan");
    fireEvent.click(within(row("f-plan")).getByRole("button", { name: "Show in folder" }));
    expect(last(navigations)).toBe("/resources/lib/user/drafts");
    expect(row("f-plan").getAttribute("aria-selected")).toBe("true");
    expect(node("user", "drafts").getAttribute("aria-current")).toBe("location");
  });
});

describe("what the page offers depends on who is reading", () => {
  it("offers New folder and Upload in the caller's own folder", () => {
    renderPage();
    expect(screen.getByRole("button", { name: "New folder" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Upload" })).toBeTruthy();
  });

  it("withholds them on Global, naming who publishes there", () => {
    seed({ ...held, global: [] });
    renderPage("/resources/lib/global");
    expect(screen.queryByRole("button", { name: "Upload" })).toBeNull();
    expect(screen.queryByRole("button", { name: "New folder" })).toBeNull();
    expect(screen.getByTestId("resources-read-only").textContent).toContain("Published by platform administrators");
  });

  it("tells an external person without uploads why their folder has no Upload (#2744)", () => {
    signIn({ persona: "client", portal: { resources: "shared", external: true, uploads: false } });
    renderPage();
    expect(screen.queryByRole("button", { name: "Upload" })).toBeNull();
    expect(screen.getByTestId("resources-uploads-off-note").textContent).toBe(
      "Uploads are not turned on for you. An administrator turns them on in your persona.",
    );
  });

  it("shows no such note to an external person whose persona lets them upload (#2744)", () => {
    signIn({ persona: "client", portal: { resources: "shared", external: true, uploads: true } });
    renderPage();
    expect(screen.getByRole("button", { name: "Upload" })).toBeTruthy();
    expect(screen.queryByTestId("resources-uploads-off-note")).toBeNull();
  });

  it("says why an empty own folder takes no files, without claiming the reader can add to it (#2744)", () => {
    seed({ ...held, user: [] });
    signIn({ persona: "client", portal: { resources: "shared", external: true, uploads: false } });
    renderPage();
    expect(screen.getByTestId("resources-uploads-off").textContent).toContain("Uploads are not turned on for you");
    expect(screen.getByTestId("resources-read-only").textContent).not.toContain("can add");
  });

  it("offers them to a platform administrator on Global", () => {
    signIn({ is_admin: true });
    renderPage("/resources/lib/global/brand");
    expect(screen.getByRole("button", { name: "Upload" })).toBeTruthy();
  });

  it("offers an upload link for the folder in view and the open links (#2844)", () => {
    linkApi.links = [
      { id: "a", scope: "user", path: "data", content_type: "text/csv", max_bytes: 1, max_files: 2, files_used: 0, created_at: "", expires_at: "" },
    ];
    renderPage();
    fireEvent.keyDown(screen.getByRole("button", { name: "Upload" }), { key: "Enter" });
    expect(screen.getByRole("menuitem", { name: /Upload links\s*1 open/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: "Upload link..." }));
    expect(screen.getByRole("heading", { name: "New upload link" })).toBeTruthy();
    expect((screen.getByLabelText("Folder in /My Resources") as HTMLInputElement).value).toBe("data");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.keyDown(screen.getByRole("button", { name: "Upload" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: /Upload links/ }));
    expect(screen.getByRole("heading", { name: "Upload links" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "New upload link..." }));
    expect(screen.getByRole("heading", { name: "New upload link" })).toBeTruthy();
    linkApi.links = [];
  });

  it("files an upload into the folder in view", () => {
    renderPage();
    fireEvent.keyDown(screen.getByRole("button", { name: "Upload" }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Many files or a folder..." }));
    expect(screen.getByTestId("upload-destination").textContent).toContain("My Resources");
    expect(within(screen.getByRole("dialog")).getByRole("combobox", { name: "Base folder" }).textContent).toContain("data");
  });
});

describe("the page's language", () => {
  it("never says library", () => {
    signIn({ is_admin: true });
    const { container } = renderPage("/admin/resources/lib/user/data", true);
    fireEvent.click(row("f-orders"));
    fireEvent.contextMenu(row("f-orders"));
    expect(container.ownerDocument.body.textContent?.toLowerCase()).not.toContain("library");
  });
});
