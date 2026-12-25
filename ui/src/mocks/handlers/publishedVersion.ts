import { http, HttpResponse } from "msw";
import type { Asset } from "@/api/portal/types";
import { versionsOfAsset } from "../data/assetHistory";
import { problem } from "./answers";
import { MOCK_READER, record, type AssetMarkState } from "./assetMarks";

/**
 * An asset's published version (#2510), over the mock library. The routes
 * mirror internal/portal/assetpublish: the owner and an editor publish (a
 * viewer gets 403), a version the asset does not keep is 400, an asset in a
 * released application 409, publishing an asset with no status or a Draft one
 * marks it Published, and each change is recorded in the status history and
 * answered with the asset as it now reads.
 */

const PORTAL_BASE = "/api/v1/portal";

export function publishedVersionHandlers(state: Pick<AssetMarkState, "assets" | "permissions">) {
  const find = (id: string) => state.assets.find((a) => a.id === id && !a.deleted_at);
  /** The asset the caller may publish, or the refusal. */
  const editable = (id: string): Asset | Response => {
    const asset = find(id);
    if (!asset) return HttpResponse.json({ detail: "asset not found" }, { status: 404 });
    const perm = state.permissions.get(asset.id);
    if (perm !== undefined && perm !== "editor") {
      return HttpResponse.json({ detail: "only the owner or an editor can publish this asset" }, { status: 403 });
    }
    if ((asset.released_version ?? 0) > 0) {
      return HttpResponse.json(
        { detail: "this asset is in a released application: its release sets the version readers see" },
        { status: 409 },
      );
    }
    return asset;
  };

  function publish(asset: Asset, version: number) {
    const was = asset.published_version ?? 0;
    asset.published_version = version;
    record(asset.id, { kind: "published", from: was ? String(was) : undefined, to: String(version) });
    if (!asset.status || asset.status.value === "draft") {
      record(asset.id, { kind: "status", from: asset.status?.value, to: "published" });
      asset.status = { value: "published", set_by: MOCK_READER, set_at: new Date().toISOString() };
    }
    return HttpResponse.json(asset);
  }

  return [
    http.put(`${PORTAL_BASE}/assets/:id/published-version`, async ({ params, request }) => {
      const asset = editable(params.id as string);
      if (asset instanceof Response) return asset;
      const body = (await request.json().catch(() => ({}))) as { version?: unknown };
      const version = typeof body.version === "number" ? body.version : 0;
      if (!Number.isInteger(version) || version < 1) {
        return HttpResponse.json({ detail: "invalid request body" }, { status: 400 });
      }
      if (version > asset.current_version) {
        return HttpResponse.json({ detail: `invalid published version: version ${version} is not stored` }, { status: 400 });
      }
      return publish(asset, version);
    }),

    http.post(`${PORTAL_BASE}/assets/:id/published-version/latest`, async ({ params, request }) => {
      const asset = editable(params.id as string);
      if (asset instanceof Response) return asset;
      const { version = 0 } = (await request.json().catch(() => ({}))) as { version?: number };
      const now = asset.current_version;
      if (version && version !== now) {
        const last = versionsOfAsset(asset).find((v) => v.version === now);
        return problem(409, `${asset.name} has version ${now} now, and you looked at version ${version}. Look at version ${now} first. Nothing was changed.`, {
          type: "urn:mcp-data-platform:problem:newer-version", version, latest_version: now, changed_by: last?.created_by, changed_at: last?.created_at,
        });
      }
      return publish(asset, asset.current_version);
    }),

    http.delete(`${PORTAL_BASE}/assets/:id/published-version`, ({ params }) => {
      const asset = editable(params.id as string);
      if (asset instanceof Response) return asset;
      const was = asset.published_version ?? 0;
      if (was) record(asset.id, { kind: "published", from: String(was) });
      delete asset.published_version;
      return HttpResponse.json(asset);
    }),
  ];
}
