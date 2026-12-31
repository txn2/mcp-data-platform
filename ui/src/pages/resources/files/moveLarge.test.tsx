import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { scopeOf } from "@/api/portal/hooks/fileActions";
import { ME, openPage, signIn } from "@/pages/assets/testLibrary";
import { FileWindow } from "./FileWindow";
import { fileItem, folderItem, type Kept } from "./items";

// A folder moves in one piece, up to the server's limit, and one over it says
// what can be moved instead (#3730).

const MOVE = "/api/v1/resources/folders/move";
const PLAN = { from: "photos", to: "archive/photos", size_bytes: 10, folders: 1, conflicts: [], conflict_count: 0, sites: { names: [], others: 0 }, readers_now: "", readers_after: "", moved: [] };

const folder = (files: number, name = "photos") => folderItem({ library: "global", path: name, name, files, size_bytes: 1, new: 0, may_change: true });
const files = (n: number) => Array.from({ length: n }, (_, i) => fileItem({ id: `f${i}`, name: `f${i}.txt`, library: "global", path: "photos", filename: `f${i}.txt` } as never));

function move(items: Kept[], ...first: HttpHandler[]) {
  const done = vi.fn();
  const sent = openPage("/resources/lib/global", ({ onNavigate }) => (
    <FileWindow doing={{ what: "move", items, onto: { library: "global", path: "archive" } }} place={{ library: "global", path: "" }} from={{} as never} mine={ME} scope={(l) => scopeOf(l, ME)} onClose={() => {}} onDone={done} onNavigate={onNavigate} />
  ), ...first);
  return { sent, done };
}

beforeEach(() => signIn(true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("moves a folder of 501 files as one", async () => {
  const { sent, done } = move([folder(501)], http.post(MOVE, () => HttpResponse.json({ ...PLAN, files: 501 })));
  expect(await screen.findByText("501 files will be moved.")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Move here" }));
  await waitFor(() => expect(done).toHaveBeenCalled());
  const moves = sent.filter((r) => r.path === MOVE).map((r) => (r.body as { dry_run?: boolean }).dry_run ?? false);
  expect(moves).toEqual([true, false]);
});

it("counts the files that were selected themselves, and no folder beside them", async () => {
  move([...files(500), folder(9_000)]);
  expect(await screen.findByRole("button", { name: "Move here" })).toBeInTheDocument();
  cleanup();
  move(files(501));
  expect(await screen.findByText("Too many items to move at once")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Move here" })).toBeNull();
});

const refused = (large: object) => http.post(MOVE, () => HttpResponse.json({ error: "too many files", too_large: { files: 61_340, limit: 20_000, at_once: 500, ...large } }, { status: 409 }));

it("names the folders in one that is too large, and does not move it", async () => {
  const { sent } = move([folder(61_340)], refused({ direct: 1_204, more_folders: 3, folders: [{ path: "photos/maps", files: 18_420 }, { path: "photos/raw", files: 31_016 }] }));
  const note = (await screen.findByText("This folder has 61,340 files. One move takes up to 20,000.")).closest<HTMLElement>("div")!.parentElement!;
  expect(within(note).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["maps18,420 files", "raw31,016 files, more than one move takes", "3 more folders"]);
  expect(note).toHaveTextContent("1,204 files are not in any of these folders.");
  expect(note).toHaveTextContent("up to 500 at a time");
  fireEvent.click(screen.getByRole("button", { name: "Move here" }));
  // Beside the button, and said again to a screen reader.
  expect((await screen.findAllByText("This folder is too large to move at once.")).length).toBeGreaterThan(0);
  expect(sent.filter((r) => r.path === MOVE && !(r.body as { dry_run?: boolean }).dry_run)).toEqual([]);
});

it("says what to do with one that has no folders in it", async () => {
  move([folder(24_918)], refused({ files: 24_918, direct: 24_918, folders: [] }));
  expect(await screen.findByText(/It has no folders in it\. Open the folder, select the files and move them, up to 500 at a time/)).toBeInTheDocument();
});

it("says of one among several that it is moved on its own", async () => {
  const { done } = move([folder(61_340), folder(3, "maps")], http.post(MOVE, async ({ request }) => {
    const { from } = (await request.json()) as { from: string };
    return from === "maps" ? HttpResponse.json({ ...PLAN, files: 3 }) : HttpResponse.json({ error: "too many files", too_large: { files: 61_340, limit: 20_000, at_once: 500, direct: 0, folders: [] } }, { status: 409 });
  }));
  fireEvent.click(await screen.findByRole("button", { name: "Move here" }));
  await waitFor(() => expect(done).toHaveBeenCalled());
  expect(JSON.stringify(done.mock.calls[0])).toContain("it has more files than one move takes. Move it individually to see details");
});
