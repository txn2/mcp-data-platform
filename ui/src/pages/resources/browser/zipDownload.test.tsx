import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { Resource } from "@/api/resources/types";
import type { ZipLink } from "@/api/resources/links";
import type { Download } from "@/components/download/useDownload";
import type { ResourceRoot } from "../scopes";
import type { Entry } from "./model";

const saved = vi.hoisted(() => ({ blobs: [] as { name: string; size: number }[] }));
vi.mock("@/components/attributes/AttributesCard", () => ({ AttributesCard: () => null }));
vi.mock("@/lib/download", async (importActual) => ({
  ...(await importActual<typeof import("@/lib/download")>()),
  saveBlob: (blob: Blob, name: string) => saved.blobs.push({ name, size: blob.size }),
}));

import {
  copiedZipMessage,
  downloadZip,
  isTooLarge,
  leftOutNotice,
  linkPath,
  selectionFileCount,
  tooManyMessage,
  zipFileName,
  zipSelection,
} from "./zipDownload";
import { useZipDownload, ZIP_KEY, type ZipControls } from "./useZipDownload";
import { ZipNotices } from "./ZipControls";
import { SelectionBar } from "./Chrome";
import { PreviewPane, type PaneActions } from "./PreviewPane";

const root: ResourceRoot = {
  key: "user",
  label: "My Resources",
  target: { scope: "user", scope_id: "u-1" },
  params: { scope: "user", scope_id: "u-1" },
};

const file = (id: string, name: string): Entry => ({
  kind: "file",
  key: id,
  name,
  resource: { id, filename: name, size_bytes: 1024 } as Resource,
});
const folder = (path: string, count: number): Entry => ({
  kind: "folder",
  key: `d:${path}`,
  name: path.split("/").pop()!,
  path,
  count,
});

const picked = [
  file("r1", "orders-2026-q3.csv"),
  file("r2", "customers-2026-q3.csv"),
  file("r3", "refunds-2026-q3.csv"),
  folder("2026-q3/raw", 3),
];

const link = (over: Partial<ZipLink> = {}): ZipLink => ({
  url: "https://data.example.com/api/v1/resources/zips/AQ0/2026-q3.zip",
  expires: "single_download",
  expires_at: "2026-12-15T13:00:00Z",
  name: "2026-q3.zip",
  files: 4,
  left_out: [],
  ...over,
});

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

let calls: { url: string; init?: RequestInit }[] = [];
function stubFetch(answer: (url: string) => Response) {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, init });
      return answer(url);
    }),
  );
}

beforeEach(() => {
  saved.blobs = [];
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("the helpers", () => {
  it("counts only the files picked one by one, and refuses more than a thousand of them", () => {
    expect(selectionFileCount(picked)).toBe(3);
    expect(selectionFileCount([folder("all", 25000)])).toBe(0);
    expect(tooManyMessage(1000)).toBeNull();
    expect(tooManyMessage(1240)).toBe(
      "A download holds up to 1,000 files picked one by one. This selection has 1,240. Select fewer, or download their folder.",
    );
    expect(isTooLarge("This folder comes to 15 GB, and a zip can hold up to 10 GB (Admin > Settings > Resources).")).toBe(true);
    expect(isTooLarge("db down")).toBe(false);
  });

  it("asks for the selected files and folders in the folder in view", () => {
    expect(zipSelection(root, "2026-q3", picked, "6h")).toEqual({
      scope: "user",
      scope_id: "u-1",
      path: "2026-q3",
      ids: ["r1", "r2", "r3"],
      folders: ["2026-q3/raw"],
      expires: "6h",
    });
    const global: ResourceRoot = { ...root, params: { scope: "global" } };
    expect(zipSelection(global, "", [file("r1", "a.csv")])).toEqual({
      scope: "global",
      path: "",
      ids: ["r1"],
      folders: [],
    });
    expect(zipFileName("exports/2026-q3/")).toBe("2026-q3.zip");
    expect(zipFileName("")).toBe("files.zip");
  });

  it("names the files left out, and how many are in the zip", () => {
    expect(leftOutNotice(link(), picked)).toBeNull();
    const two = leftOutNotice(
      link({
        left_out: [
          { id: "r2", reason: "x" },
          { id: "r3", reason: "x" },
        ],
      }),
      picked,
    )!;
    expect(two.title).toBe("2 files were left out of 2026-q3.zip");
    expect(two.lead).toBe("You can view them but not download them:");
    expect(two.names).toEqual(["customers-2026-q3.csv", "refunds-2026-q3.csv"]);
    expect(two.tail).toBe("The other 4 are in it.");
    const one = leftOutNotice(link({ files: 1, left_out: [{ id: "gone", reason: "x" }] }), picked)!;
    expect(one.title).toBe("1 file was left out of 2026-q3.zip");
    expect(one.names).toEqual(["gone"]);
    expect(one.tail).toBe("The other 1 is in it.");
  });

  it("reads a link on the platform the page is served from", () => {
    expect(linkPath("https://data.example.com/api/v1/resources/zips/AQ0/a.zip?x=1")).toBe(
      "/api/v1/resources/zips/AQ0/a.zip?x=1",
    );
    expect(linkPath("/relative")).toBe("/relative");
    expect(copiedZipMessage(link())).toBe("Copied a link to 2026-q3.zip for a single download");
    expect(copiedZipMessage(link({ expires: "6h" }))).toBe("Copied a link to 2026-q3.zip that works for 6 hours");
  });
});

describe("downloadZip", () => {
  it("mints a single-download link, then saves the zip under its name", async () => {
    stubFetch((url) =>
      url.endsWith("/zip-links")
        ? json(link({ left_out: [{ id: "r2", reason: "x" }] }))
        : new Response(new Uint8Array(22)),
    );
    const notices: unknown[] = [];
    const phases: string[] = [];
    const why = await downloadZip(zipSelection(root, "2026-q3", picked, "6h"), picked, (n) => notices.push(n))((p) =>
      phases.push(p.phase),
    );
    expect(why).toBeNull();
    expect(calls[0]!.url).toBe("/api/v1/resources/zip-links");
    expect(JSON.parse(String(calls[0]!.init?.body))).toMatchObject({
      expires: "single_download",
      ids: ["r1", "r2", "r3"],
    });
    expect(calls[1]!.url).toBe("/api/v1/resources/zips/AQ0/2026-q3.zip");
    expect(calls[1]!.init?.credentials).toBe("omit");
    expect(saved.blobs).toEqual([{ name: "2026-q3.zip", size: 22 }]);
    expect(phases[0]).toBe("preparing");
    expect(notices).toHaveLength(1);
  });

  it("says why when the link is refused or the zip is not served", async () => {
    stubFetch(() => json({ error: "none of the selected files can be downloaded" }, 400));
    expect(await downloadZip(zipSelection(root, "", picked), picked, () => undefined)(() => undefined)).toBe(
      "none of the selected files can be downloaded",
    );
    stubFetch((url) => (url.endsWith("/zip-links") ? json(link()) : new Response("", { status: 410 })));
    expect(await downloadZip(zipSelection(root, "", picked), picked, () => undefined)(() => undefined)).toBe(
      "It is no longer here. Reload the page to see what is.",
    );
    expect(saved.blobs).toEqual([]);
  });
});

function fakeDownload(over: Partial<Download> = {}): Download {
  return {
    name: "",
    key: "",
    kind: "file",
    progress: null,
    busy: false,
    failure: null,
    lost: false,
    waitUntil: null,
    saved: null,
    cancel: vi.fn(),
    run: vi.fn(async () => undefined),
    retry: vi.fn(),
    dismiss: vi.fn(),
    ...over,
  };
}

describe("useZipDownload", () => {
  it("runs one zip download, and copies a link that remembers what it left out", async () => {
    const download = fakeDownload();
    const show = vi.fn();
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    stubFetch(() => json(link({ expires: "6h", left_out: [{ id: "r3", reason: "x" }] })));
    const { result } = renderHook(() => useZipDownload(root, "2026-q3", picked, download, show));
    expect(result.current.tooMany).toBeNull();
    act(() => result.current.start());
    expect(download.run).toHaveBeenCalledWith("2026-q3.zip", expect.any(Function), ZIP_KEY);

    act(() => result.current.copy("6h"));
    await waitFor(() => expect(show).toHaveBeenCalledWith("Copied a link to 2026-q3.zip that works for 6 hours"));
    expect(writeText).toHaveBeenCalledWith(link().url);
    expect(result.current.notice?.names).toEqual(["refunds-2026-q3.csv"]);
    act(() => result.current.dismiss());
    expect(result.current.notice).toBeNull();
  });

  it("starts nothing for too big a selection, and tells a running download apart", async () => {
    const show = vi.fn();
    const big = Array.from({ length: 1001 }, (_, i) => file(`r${i}`, `f${i}.csv`));
    const download = fakeDownload({ busy: true, name: "a.csv", key: "r1" });
    expect(renderHook(() => useZipDownload(root, "", [folder("all", 25000), file("r1", "a.csv")], download, show)).result.current.tooMany).toBeNull();
    stubFetch(() => json(link()));
    const { result } = renderHook(() => useZipDownload(root, "", big, download, show));
    act(() => result.current.start());
    act(() => result.current.copy("single_download"));
    expect(download.run).not.toHaveBeenCalled();
    expect(calls).toHaveLength(0);
    expect(show).toHaveBeenCalledWith(result.current.tooMany);
    expect(result.current.blocked).toBe("a.csv is downloading");

    const mine = renderHook(() =>
      useZipDownload(
        root,
        "",
        picked,
        fakeDownload({ busy: true, key: ZIP_KEY, progress: { phase: "preparing" } }),
        show,
      ),
    );
    expect(mine.result.current.blocked).toBeNull();
    expect(mine.result.current.progress).toEqual({ phase: "preparing" });

    stubFetch(() => json({ error: "db down" }, 400));
    const failing = renderHook(() => useZipDownload(root, "", picked, fakeDownload(), show));
    act(() => failing.result.current.copy("single_download"));
    await waitFor(() => expect(show).toHaveBeenCalledWith("The link couldn't be made: db down"));
    expect(failing.result.current.tooMany).toBeNull();
  });

  it("zips one picked folder as itself, and holds a refusal of its size until the selection changes", async () => {
    const show = vi.fn();
    const refusal = "This folder comes to 15 GB, and a zip can hold up to 10 GB (Admin > Settings > Resources).";
    stubFetch(() => json({ error: refusal }, 400));
    const one = [folder("2026-q3/raw", 25000)];
    const download = fakeDownload();
    const { result, rerender } = renderHook(({ sel }) => useZipDownload(root, "2026-q3", sel, download, show), {
      initialProps: { sel: one },
    });
    act(() => result.current.start());
    expect(download.run).toHaveBeenCalledWith("raw.zip", expect.any(Function), ZIP_KEY);
    act(() => result.current.copy("6h"));
    await waitFor(() => expect(result.current.tooMany).toBe(refusal));
    expect(JSON.parse(String(calls[0]!.init?.body))).toMatchObject({ path: "2026-q3/raw", folders: ["2026-q3/raw"] });
    rerender({ sel: [folder("2026-q3/raw/day-1", 40)] });
    expect(result.current.tooMany).toBeNull();
  });
});

const controls = (over: Partial<ZipControls> = {}): ZipControls => ({
  tooMany: null,
  progress: null,
  blocked: null,
  notice: null,
  start: vi.fn(),
  copy: vi.fn(),
  dismiss: vi.fn(),
  ...over,
});

const actions: PaneActions = {
  onOpen: vi.fn(),
  onDownload: vi.fn(),
  onCopyURI: vi.fn(),
  onCopyLink: vi.fn(),
  onRename: vi.fn(),
  onMove: vi.fn(),
  onTag: vi.fn(),
  onDelete: vi.fn(),
  onTagFilter: vi.fn(),
  onNavigate: vi.fn(),
};

describe("the controls", () => {
  it("offers Download and Copy link for one folder, with its size, and says why a folder too large is refused", () => {
    const zip = controls();
    const big = { ...folder("2026-q3/raw", 25000), bytes: 3 * 2 ** 30 };
    const view = render(<PreviewPane picked={[big]} root={root} path="2026-q3" here={0} canWrite={false} actions={{ ...actions, zip }} />);
    expect(screen.getByText(/25,000 files · 3 GB|25000 files · 3 GB/)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("download"));
    expect(zip.start).toHaveBeenCalled();
    expect(screen.getByRole("button", { name: /copy link/i })).toBeInTheDocument();
    view.unmount();

    const tooMany = "This folder comes to 15 GB, and a zip can hold up to 10 GB (Admin > Settings > Resources).";
    render(<PreviewPane picked={[big]} root={root} path="2026-q3" here={0} canWrite={false} actions={{ ...actions, zip: controls({ tooMany }) }} />);
    expect(screen.getByTestId("zip-too-many")).toHaveTextContent(tooMany);
    expect(screen.getByTestId("download")).toBeDisabled();
  });

  it("offers Download in the selection bar for two or more items", () => {
    const zip = controls();
    const bar = (count: number) =>
      render(
        <SelectionBar
          count={count}
          zip={zip}
          canAct={false}
          canMove={false}
          onMove={vi.fn()}
          onTag={vi.fn()}
          onDelete={vi.fn()}
          onClear={vi.fn()}
        />,
      );
    const one = bar(1);
    expect(screen.queryByTestId("download")).toBeNull();
    one.unmount();
    bar(6);
    expect(screen.getByText("6 selected")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("download"));
    expect(zip.start).toHaveBeenCalled();
  });

  it("shows that it runs while the zip is made", () => {
    render(
      <PreviewPane
        picked={picked}
        root={root}
        path="2026-q3"
        here={6}
        canWrite
        actions={{ ...actions, zip: controls({ progress: { phase: "preparing" } }) }}
      />,
    );
    expect(screen.getByTestId("download")).toHaveTextContent("Downloading…");
    expect(screen.getByText("Move to...")).toBeInTheDocument();
  });

  it("disables Download with the reason for too big a selection", () => {
    const tooMany = tooManyMessage(1240)!;
    render(
      <PreviewPane
        picked={picked}
        root={root}
        path=""
        here={0}
        canWrite={false}
        actions={{ ...actions, zip: controls({ tooMany }) }}
      />,
    );
    expect(screen.getByTestId("zip-too-many")).toHaveTextContent(tooMany);
    expect(screen.getByTestId("download")).toBeDisabled();
    expect(screen.getByTestId("download")).toHaveAttribute("title", tooMany);
    expect(screen.queryByText("Move to...")).toBeNull();
  });

  it("names the files a zip left out", () => {
    const notice = leftOutNotice(
      link({
        left_out: [
          { id: "r2", reason: "x" },
          { id: "r3", reason: "x" },
        ],
      }),
      picked,
    );
    const zip = controls({ notice });
    render(<ZipNotices zip={zip} />);
    const alert = screen.getByTestId("zip-left-out");
    expect(alert).toHaveTextContent("2 files were left out of 2026-q3.zip");
    expect(alert).toHaveTextContent(
      "You can view them but not download them: customers-2026-q3.csv, refunds-2026-q3.csv. The other 4 are in it.",
    );
    fireEvent.click(screen.getByText("Dismiss"));
    expect(zip.dismiss).toHaveBeenCalled();
  });

  it("shows nothing when the zip held every file", () => {
    const { container } = render(<ZipNotices zip={controls()} />);
    expect(container).toBeEmptyDOMElement();
  });
});
