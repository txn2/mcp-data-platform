import { http, HttpResponse } from "msw";
import type { Share } from "@/api/portal/types";
import { allFiles, isShared, shareRow } from "../data/fileStore";

// Files shared with the caller (#2258), for the demo and the screenshots.

const fileShares: Record<string, Share[]> = {};

function shareOf(resourceID: string, body: Record<string, string>): Share {
  return {
    id: `rshare-${Math.random().toString(36).slice(2, 8)}`,
    asset_id: "",
    resource_id: resourceID,
    token: "",
    created_by: "you@example.com",
    shared_with_email: body["shared_with_email"],
    shared_with_persona: body["shared_with_persona"],
    permission: (body["permission"] as Share["permission"]) || "viewer",
    access_mode: "restricted",
    revoked: false,
    access_count: 0,
    created_at: new Date().toISOString(),
  };
}

export const fileShareHandlers = [
  // Registered ahead of /api/v1/resources/:id, which would read the name as an id.
  http.get("/api/v1/resources/shared-with-me", () =>
    HttpResponse.json({
      resources: allFiles.filter(isShared).map((resource) => {
        const { by, at, may } = shareRow(resource).shared!;
        return { resource, share_id: `rshare-${resource.id}`, shared_by: by, shared_at: at, permission: may === "change" ? "editor" : "viewer" };
      }),
    }),
  ),
  http.get("/api/v1/resources/:id/shares", ({ params }) =>
    HttpResponse.json({ shares: fileShares[params["id"] as string] ?? [] }),
  ),
  http.post("/api/v1/resources/:id/shares", async ({ params, request }) => {
    const id = params["id"] as string;
    const share = shareOf(id, (await request.json()) as Record<string, string>);
    fileShares[id] = [share, ...(fileShares[id] ?? [])];
    return HttpResponse.json(share, { status: 201 });
  }),
  http.patch("/api/v1/resources/:id/shares/:shareID", async ({ params, request }) => {
    const { permission } = (await request.json()) as { permission: "viewer" | "editor" };
    const share = (fileShares[params["id"] as string] ?? []).find((s) => s.id === params["shareID"]);
    if (!share) return HttpResponse.json({ detail: "not found" }, { status: 404 });
    share.permission = permission;
    return HttpResponse.json(share);
  }),
  http.delete("/api/v1/resources/:id/shares/:shareID", ({ params }) => {
    const id = params["id"] as string;
    fileShares[id] = (fileShares[id] ?? []).filter((s) => s.id !== params["shareID"]);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post("/api/v1/resources/:id/channel-shares", async ({ request }) => {
    const body = (await request.json()) as { channel: string };
    return HttpResponse.json({ channel: body.channel, queued: 1, detail: "queued" });
  }),
];
