import { describe, expect, it } from "vitest";
import type { FolderMovePlan, Resource } from "@/api/resources/types";
import { moveMockFolder, SERVED_FOLDER } from "./folderMoves";

function file(scope: string, scope_id: string, path: string, filename: string): Resource {
  const at = [scope, ...(scope === "global" ? [] : [scope_id]), path, filename].join("/");
  return { id: filename, scope, scope_id, path, filename, display_name: filename, size_bytes: 5, uri: `mcp://${at}` } as unknown as Resource;
}

// The mock answers a folder move as the server does (#3570), so the dialog's
// cases can be looked at with no platform running.
describe("moveMockFolder", () => {
  it("plans, then moves files and stored folders to another library", () => {
    const files = [file("user", "me", "a/b", "x.csv")];
    const folders = [{ scope: "user", scope_id: "me", path: "a/empty" }];
    const body = { scope: "user", scope_id: "me", from: "a", to: "z", to_scope: "persona", to_scope_id: "ops" };
    expect(moveMockFolder({ ...body, dry_run: true }, files, folders).answer).toMatchObject({ files: 1, folders: 3, moved: [] });
    expect(files[0]!.path).toBe("a/b");
    expect(moveMockFolder(body, files, folders).status).toBe(200);
    expect(files[0]!.uri).toBe("mcp://persona/ops/z/b/x.csv");
    expect(folders[0]).toEqual({ scope: "persona", scope_id: "ops", path: "z/empty" });
  });

  it("refuses a name taken, a served folder unconfirmed, and nothing there", () => {
    const files = [file("global", "", SERVED_FOLDER.path, "x.csv"), file("global", "", "z", "x.csv")];
    const move = (to: string, confirm?: string) => moveMockFolder({ scope: "global", from: SERVED_FOLDER.path, to, confirm }, files, []);
    expect(move("z").status).toBe(409);
    const held = move("y");
    expect(held.status).toBe(409);
    const { plan } = held.answer as { plan: FolderMovePlan };
    expect(plan.sites.names).toEqual([SERVED_FOLDER.site]);
    expect(move("y", plan.confirm).status).toBe(200);
    expect(move("y").status).toBe(404);
  });
});
