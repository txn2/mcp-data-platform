import { describe, it, expect, beforeEach, vi } from "vitest";
import { getResponse, type RequestHandler } from "msw";
import type { Asset, AssetMarkEvent } from "@/api/portal/types";

// The mock published-version routes (#2510) answer as
// internal/portal/assetpublish does: the same statuses, the asset as it now
// reads, the status set when there was none or Draft, and each change in the
// status history. Each test reads fresh modules, so the history starts empty.

let assets: Asset[];
let routes: RequestHandler[];

function asset(id: string, extra: Partial<Asset> = {}): Asset {
  return { id, name: id, current_version: 5, created_at: "2026-01-05T09:00:00Z", updated_at: "2026-01-06T09:00:00Z", ...extra } as Asset;
}

beforeEach(async () => {
  vi.resetModules();
  const [{ assetMarkHandlers }, { publishedVersionHandlers }] = await Promise.all([
    import("./assetMarks"),
    import("./publishedVersion"),
  ]);
  assets = [
    asset("own"),
    asset("drafted", { status: { value: "draft", set_by: "a", set_at: "" } }),
    asset("old", { status: { value: "deprecated", set_by: "a", set_at: "" } }),
    asset("viewed"),
    asset("edited"),
    asset("released", { released_version: 2 }),
  ];
  const permissions = new Map([
    ["viewed", "viewer"],
    ["edited", "editor"],
  ]);
  routes = [...publishedVersionHandlers({ assets, permissions }), ...assetMarkHandlers({ assets, content: {}, permissions })];
});

async function call(method: string, path: string, body?: unknown) {
  const init: RequestInit = { method };
  if (body !== undefined) init.body = typeof body === "string" ? body : JSON.stringify(body);
  const res = await getResponse(routes, new Request(new URL(`/api/v1/portal/assets/${path}`, window.location.origin), init));
  if (!res) throw new Error(`no mock answers ${method} ${path}`);
  return { status: res.status, json: (await res.json()) as Asset & { detail?: string } };
}

async function history(id: string): Promise<AssetMarkEvent[]> {
  return ((await call("GET", `${id}/status/history`)).json as unknown as { events: AssetMarkEvent[] }).events;
}

describe("published-version mock routes", () => {
  it("publishes the newest only when it is the one that was looked at", async () => {
    const r = await call("POST", "own/published-version/latest", { version: 4 });
    expect(r.status).toBe(409);
    expect(r.json).toMatchObject({ type: "urn:mcp-data-platform:problem:newer-version", version: 4, latest_version: 5 });
    expect(assets[0]!.published_version).toBeUndefined();
    expect((await call("POST", "own/published-version/latest", { version: 5 })).status).toBe(200);
  });

  it("publishes a version, marks an asset with no status Published, and records both", async () => {
    const r = await call("PUT", "own/published-version", { version: 3 });
    expect(r.status).toBe(200);
    expect(r.json).toMatchObject({ published_version: 3, status: { value: "published" } });
    const events = await history("own");
    expect(events.map((e) => [e.kind, e.from, e.to])).toEqual([
      ["status", undefined, "published"],
      ["published", undefined, "3"],
    ]);
  });

  it("publishes the latest, moving the pin, and Draft becomes Published while Deprecated stays", async () => {
    await call("PUT", "drafted/published-version", { version: 2 });
    const r = await call("POST", "drafted/published-version/latest");
    expect(r.json).toMatchObject({ published_version: 5, status: { value: "published" } });
    expect((await history("drafted"))[0]).toMatchObject({ kind: "published", from: "2", to: "5" });

    const d = await call("POST", "old/published-version/latest");
    expect(d.json).toMatchObject({ published_version: 5, status: { value: "deprecated" } });
  });

  it("stops pinning and records it, leaving the status", async () => {
    await call("PUT", "own/published-version", { version: 3 });
    const r = await call("DELETE", "own/published-version");
    expect(r.status).toBe(200);
    expect(r.json.published_version).toBeUndefined();
    expect(r.json.status?.value).toBe("published");
    expect((await history("own"))[0]).toMatchObject({ kind: "published", from: "3" });
    expect((await history("own"))[0]?.to).toBeUndefined();
  });

  it("lets an editor publish and refuses a viewer, a released asset, a bad body and a version not stored", async () => {
    expect((await call("PUT", "edited/published-version", { version: 1 })).status).toBe(200);
    expect((await call("PUT", "viewed/published-version", { version: 1 })).status).toBe(403);
    expect((await call("POST", "viewed/published-version/latest")).status).toBe(403);
    expect((await call("DELETE", "viewed/published-version")).status).toBe(403);
    expect((await call("PUT", "released/published-version", { version: 1 })).status).toBe(409);
    expect((await call("POST", "released/published-version/latest")).status).toBe(409);
    expect((await call("PUT", "own/published-version", { version: 0 })).status).toBe(400);
    expect((await call("PUT", "own/published-version", { version: "three" })).status).toBe(400);
    expect((await call("PUT", "own/published-version", "not json")).status).toBe(400);
    expect((await call("PUT", "own/published-version", { version: 6 })).status).toBe(400);
    expect((await call("DELETE", "nope/published-version")).status).toBe(404);
  });
});
