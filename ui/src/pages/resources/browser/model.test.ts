import { describe, expect, it } from "vitest";
import type { Resource } from "@/api/resources/types";
import {
  fileEntries,
  folderEntries,
  folderOfKey,
  freshFolderName,
  nextSort,
  pickRange,
  shortDate,
  sortDirection,
  sortFolders,
} from "./model";
import { folderName } from "../parts/pathRules";

const folders = [
  { path: "data", count: 3, updated_at: "2026-09-01T00:00:00Z" },
  { path: "data/weekly", count: 2, updated_at: "2026-09-10T00:00:00Z" },
  { path: "data/archive", count: 0, updated_at: "2026-08-01T00:00:00Z" },
  { path: "data/weekly/old", count: 1 },
  { path: "brand", count: 1 },
];

describe("the folder rows of one level", () => {
  it("are the folders directly inside it, deeper ones counted in them", () => {
    expect(folderEntries(folders, "").map((e) => e.key)).toEqual(["d:data", "d:brand"]);
    expect(folderEntries(folders, "data").map((e) => e.name)).toEqual(["weekly", "archive"]);
    expect(folderOfKey("d:data/weekly")).toBe("data/weekly");
    expect(folderOfKey("res-1")).toBeNull();
  });

  it("follow the column the files are sorted by", () => {
    const level = folderEntries(folders, "data");
    expect(sortFolders(level, "name").map((e) => e.name)).toEqual(["archive", "weekly"]);
    expect(sortFolders(level, "name_desc").map((e) => e.name)).toEqual(["weekly", "archive"]);
    expect(sortFolders(level, "updated").map((e) => e.name)).toEqual(["weekly", "archive"]);
    expect(sortFolders(level, "updated_asc").map((e) => e.name)).toEqual(["archive", "weekly"]);
    expect(sortFolders(level, "size").map((e) => e.name)).toEqual(["archive", "weekly"]);
    expect(sortFolders(level, "size_desc").map((e) => e.name)).toEqual(["weekly", "archive"]);
  });
});

describe("a header click", () => {
  it("starts Name ascending and the others newest or largest first, then toggles", () => {
    expect(nextSort("name", "updated")).toBe("name");
    expect(nextSort("name", "name")).toBe("name_desc");
    expect(nextSort("modified", "name")).toBe("updated");
    expect(nextSort("modified", "updated")).toBe("updated_asc");
    expect(nextSort("size", "name")).toBe("size_desc");
    expect(nextSort("size", "size_desc")).toBe("size");
    expect(sortDirection("size", "size_desc")).toBe("desc");
    expect(sortDirection("name", "size")).toBeNull();
    // Recently read has one order, newest first.
    expect(nextSort("lastRead", "name")).toBe("last_read");
    expect(nextSort("lastRead", "last_read")).toBe("last_read");
    expect(sortDirection("lastRead", "last_read")).toBe("desc");
  });
});

describe("a Shift-click range", () => {
  it("runs from the anchor to the row, either way, and is the row alone with no anchor", () => {
    const keys = ["a", "b", "c", "d"];
    expect(pickRange(keys, "b", "d")).toEqual(["b", "c", "d"]);
    expect(pickRange(keys, "d", "b")).toEqual(["b", "c", "d"]);
    expect(pickRange(keys, null, "c")).toEqual(["c"]);
    expect(pickRange(keys, "gone", "c")).toEqual(["c"]);
  });
});

describe("small words", () => {
  it("names a new folder that is not taken", () => {
    expect(freshFolderName([])).toBe("new-folder");
    expect(folderName(freshFolderName([]))).toBe("new-folder");
    expect(freshFolderName(["new-folder", "new-folder-2"])).toBe("new-folder-3");
  });

  it("dates a change relative to now, then by the calendar", () => {
    const now = Date.parse("2026-09-24T12:00:00Z");
    expect(shortDate("2026-09-24T08:00:00Z", now)).toBe("Today");
    expect(shortDate("2026-09-23T08:00:00Z", now)).toBe("Yesterday");
    expect(shortDate("2026-09-20T12:00:00Z", now)).toBe("4 days ago");
    expect(shortDate("2026-01-02T12:00:00Z", now)).toContain("2026");
    expect(shortDate(undefined, now)).toBe("");
    expect(shortDate("not a date", now)).toBe("");
  });
});

describe("the file rows of a listing (#3026)", () => {
  const file = (over: Partial<Resource>): Resource =>
    ({ id: "r", filename: "makefile", display_name: "makefile", tags: [], ...over }) as Resource;

  it("list a file named only by its address under the name it was given", () => {
    expect(fileEntries([file({ original_filename: "Makefile" })])[0]!.name).toBe("Makefile");
  });

  it("keep a display name someone chose, and a file with no recorded name as it was", () => {
    expect(fileEntries([file({ display_name: "Build rules", original_filename: "Makefile" })])[0]!.name).toBe("Build rules");
    expect(fileEntries([file({ filename: "report-q3.pdf", display_name: "report-q3.pdf" })])[0]!.name).toBe("report-q3.pdf");
  });
});

