import { describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import type { ResourceRoot } from "../scopes";
import type { Entry } from "./model";
import type { useFolderData } from "./useFolderData";

// Which of the listed files and folders are in a project, by kind.
const linked: Record<string, Record<string, unknown[]>> = {
  resource: { "res-1": [{ id: "prj_web" }], "res-2": [] },
  resource_folder: { "global/data": [], "global/brand": [{ id: "prj_web" }] },
};
vi.mock("@/api/portal/hooks/projects", () => ({
  useItemsProjects: (kind: string, ids: string[]) => ({ data: ids.length > 0 ? linked[kind] : undefined }),
}));

import { useUnlinked } from "./useUnlinked";

const root = { key: "global", target: { scope: "global" } } as unknown as ResourceRoot;
const entries = [
  { kind: "folder", path: "data" },
  { kind: "folder", path: "brand" },
  { kind: "file", resource: { id: "res-1" } },
  { kind: "file", resource: { id: "res-2" } },
  { kind: "file", resource: { id: "res-new" } },
] as unknown as Entry[];
const held = { entries, fileTotal: 3, isLoading: false } as unknown as ReturnType<typeof useFolderData>;

describe("useUnlinked (#3157)", () => {
  it("leaves a folder's listing as it is until the page is filtered to no project", () => {
    expect(renderHook(() => useUnlinked(held, root, false)).result.current).toBe(held);
  });

  it("keeps only what is known to be in no project, and counts the files left", () => {
    const { entries: kept, fileTotal } = renderHook(() => useUnlinked(held, root, true)).result.current;
    expect(kept).toEqual([entries[0], entries[3]]);
    expect(fileTotal).toBe(1);
  });
});
