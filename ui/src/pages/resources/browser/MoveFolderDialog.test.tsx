import { beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";

const fetchJSON = vi.hoisted(() => vi.fn());
vi.mock("@/api/resources/client", () => ({ resourceFetch: fetchJSON, resourceFetchRaw: vi.fn() }));

import type { FolderMovePlan } from "@/api/resources/types";
import { projectRoot, type ResourceRoot } from "../scopes";
import { MoveFolderDialog } from "./MoveFolderDialog";
import type { FolderPlace } from "./folderMove";

// Move to on one folder, to its own library or another (#3570).

const MINE: ResourceRoot = { key: "user", label: "My Resources", target: { scope: "user", scope_id: "sub-1" }, params: { scope: "user" } };
const MARKETING: ResourceRoot = {
  key: "marketing",
  label: "marketing",
  target: { scope: "persona", scope_id: "marketing" },
  params: { scope: "persona", scope_id: "marketing" },
};
const GLOBAL: ResourceRoot = { key: "global", label: "Global", target: { scope: "global", scope_id: "" }, params: { scope: "global" } };
const BRAND = projectRoot("prj_1", "Brand refresh");
const FROM: FolderPlace = { root: MINE, path: "drafts/brand-guide" };

const PLAN: FolderMovePlan = {
  from: FROM.path,
  to: "brand/brand-guide",
  files: 340,
  size_bytes: 52428800,
  folders: 12,
  conflicts: [],
  conflict_count: 0,
  sites: { names: [], others: 0 },
  readers_now: "only you, and administrators",
  readers_after: "everyone in the marketing persona, and administrators",
  moved: [],
};

/** The bodies of the dry runs asked for, in order. */
let asked: Record<string, unknown>[] = [];

function answers(plan: FolderMovePlan | (() => Promise<FolderMovePlan>)) {
  asked = [];
  fetchJSON.mockImplementation(async (path: string, init?: RequestInit) => {
    if (path.startsWith("/facets")) {
      const folders = path.includes("persona") ? ["brand", "brand/logos"] : ["drafts", "drafts/brand-guide", "drafts/brand-guide/logos", "data"];
      return { folders: folders.map((p) => ({ path: p, count: 1 })), tags: [] };
    }
    asked.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
    return typeof plan === "function" ? plan() : plan;
  });
}

function open(over: Partial<Parameters<typeof MoveFolderDialog>[0]> = {}) {
  const onMove = vi.fn(async () => undefined);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MoveFolderDialog from={FROM} libraries={[MINE, MARKETING, GLOBAL, BRAND]} canFile={() => true} onClose={vi.fn()} onMove={onMove} {...over} />
    </QueryClientProvider>,
  );
  return onMove;
}

const move = () => screen.getByRole("button", { name: "Move folder" });

async function toMarketing() {
  fireEvent.change(screen.getByLabelText("Library"), { target: { value: "marketing" } });
  fireEvent.click(await screen.findByRole("option", { name: "brand" }));
}

beforeEach(() => {
  fetchJSON.mockReset();
});

describe("MoveFolderDialog", () => {
  it("lists only the libraries the caller writes, the projects under their own heading", async () => {
    answers(PLAN);
    open();
    const library = screen.getByLabelText("Library");
    expect(within(library).getAllByRole("option").map((o) => o.textContent)).toEqual(["My Resources", "marketing persona", "Global", "Brand refresh"]);
    expect(within(library).getByRole("group", { name: "Projects" })).toBeInTheDocument();
    // Its own subtree is not offered, and where it already is moves nothing.
    expect(await screen.findByRole("option", { name: "data" })).toBeInTheDocument();
    expect(within(screen.getByTestId("move-picker")).queryByRole("option", { name: "logos" })).toBeNull();
    expect(screen.getByTestId("move-destination")).toHaveTextContent("Choose another library, folder or name.");
    expect(move()).toBeDisabled();
    expect(asked).toEqual([]);
  });

  it("says how much moves and who can open it before and after, then moves it", async () => {
    answers(PLAN);
    const onMove = open();
    await toMarketing();
    const plan = await screen.findByTestId("move-plan");
    expect(plan).toHaveTextContent("340 files (50 MB) in 12 folders.");
    expect(within(plan).getByTestId("move-readers").textContent).toBe(
      "Can open the files nowOnly you, and administratorsAfter the moveEveryone in the marketing persona, and administrators",
    );
    expect(asked[asked.length - 1]).toEqual({
      scope: "user",
      scope_id: "sub-1",
      from: "drafts/brand-guide",
      to: "brand/brand-guide",
      to_scope: "persona",
      to_scope_id: "marketing",
      dry_run: true,
    });
    fireEvent.click(move());
    await waitFor(() => expect(onMove).toHaveBeenCalledWith({ root: MARKETING, path: "brand/brand-guide" }, ""));
  });

  it("names what is taken there and moves nothing until the place or the name changes", async () => {
    answers({ ...PLAN, conflicts: [{ uri: "mcp://persona/marketing/brand/brand-guide/", name: "the folder brand/brand-guide" }, { uri: "mcp://x", name: "" }], conflict_count: 5 });
    open();
    await toMarketing();
    const taken = await screen.findByTestId("move-conflicts");
    expect(taken).toHaveTextContent("the folder brand/brand-guide");
    expect(taken).toHaveTextContent("A file you cannot open");
    expect(taken).toHaveTextContent("And 3 more.");
    expect(move()).toBeDisabled();
    answers(PLAN);
    fireEvent.change(screen.getByLabelText("Folder name"), { target: { value: "Brand Guide 2027" } });
    expect(screen.getByText("brand-guide-2027")).toBeInTheDocument();
    await waitFor(() => expect(move()).toBeEnabled());
    expect(asked[asked.length - 1]).toMatchObject({ to: "brand/brand-guide-2027" });
  });

  it("names the sites that stop serving it and waits for a confirmation, asked again for another place", async () => {
    answers({ ...PLAN, sites: { names: ["docs"], others: 2 }, confirm: "c1" });
    const onMove = open();
    await toMarketing();
    expect(await screen.findByTestId("move-sites")).toHaveTextContent("served by the site docs and 2 sites you cannot open");
    expect(move()).toBeDisabled();
    fireEvent.click(screen.getByLabelText("Move it anyway"));
    expect(move()).toBeEnabled();
    fireEvent.click(screen.getByRole("option", { name: "logos" }));
    expect(await screen.findByLabelText("Move it anyway")).not.toBeChecked();
    expect(move()).toBeDisabled();
    fireEvent.click(screen.getByLabelText("Move it anyway"));
    fireEvent.click(move());
    await waitFor(() => expect(onMove).toHaveBeenCalledWith({ root: MARKETING, path: "brand/logos/brand-guide" }, "c1"));
  });

  it("says it is moving, holds the dialog, and shows what refused it", async () => {
    answers(PLAN);
    let refuse: (err: Error) => void = () => undefined;
    open({ onMove: () => new Promise<void>((_, reject) => (refuse = reject)) });
    await toMarketing();
    await waitFor(() => expect(move()).toBeEnabled());
    fireEvent.click(move());
    expect(await screen.findByTestId("move-progress")).toHaveTextContent("Moving the folder. All of it moves, or none of it does.");
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    refuse(new Error("the folder changed while it was being moved; nothing was moved, so try again"));
    expect(await screen.findByRole("alert")).toHaveTextContent("nothing was moved, so try again");
    expect(screen.queryByTestId("move-progress")).toBeNull();
  });

  it("shows a refused plan, such as a file the caller cannot remove", async () => {
    answers(() => Promise.reject(new Error("you may not move every file out of that library")));
    open();
    await toMarketing();
    expect(await screen.findByRole("alert")).toHaveTextContent("you may not move every file out of that library");
    expect(move()).toBeDisabled();
  });

  it("offers a grantee only the folders their grants cover", async () => {
    answers(PLAN);
    open({ from: { root: GLOBAL, path: "drafts/brand-guide" }, libraries: [GLOBAL, MINE], canFile: (r, p) => r.key !== "global" || p.startsWith("drafts") });
    await screen.findByRole("option", { name: "drafts" });
    expect(within(screen.getByTestId("move-picker")).getAllByRole("option").map((o) => o.textContent)).toEqual(["drafts"]);
  });
});
