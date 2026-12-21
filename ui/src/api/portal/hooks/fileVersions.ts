import { useQuery } from "@tanstack/react-query";
import { BASE_URL as RESOURCES_URL, resourceFetchRaw } from "@/api/resources/client";
import type { ResourceVersion } from "@/api/resources/types";
import { BASE_URL, apiFetchRaw } from "../client";

// One version of a stored file, a managed resource or an asset, as the pages
// that open and compare versions read it: the same shape and the same hook for
// both, each from its own route, which decides who may read it.

/** StoredFileKind is the kind of stored file a reference names. */
export type StoredFileKind = "resource" | "asset";

/** FileVersion is one saved version of a file. */
export interface FileVersion {
  version: number;
  content_type: string;
  size_bytes: number;
  created_by: string;
  created_at: string;
  change_summary?: string;
  metadata?: Record<string, unknown>;
}

/** StoredFile names a file whose versions are read. */
export interface StoredFile {
  kind: StoredFileKind;
  id: string;
  name: string;
}

/** resourceFileVersion is a resource's version in the shape an asset's has. */
export function resourceFileVersion(v: ResourceVersion): FileVersion {
  return {
    version: v.version,
    content_type: v.mime_type,
    size_bytes: v.size_bytes,
    created_by: v.uploader_email || v.uploader_sub,
    created_at: v.created_at,
    change_summary: v.change_summary,
    metadata: v.metadata,
  };
}

/** versionContentUrl is where a version's bytes are read. */
export function versionContentUrl(id: string, version: number, kind: StoredFileKind = "asset"): string {
  const path = `/${encodeURIComponent(id)}/versions/${version}/content`;
  return kind === "resource" ? `${RESOURCES_URL}${path}` : `${BASE_URL}/assets${path}`;
}

/** useVersionContent reads a version's text; an empty id reads nothing. */
export function useVersionContent(id: string, version: number, kind: StoredFileKind = "asset") {
  return useQuery({
    // By id first, which a write to the file invalidates.
    queryKey: ["version-content", id, kind, version],
    queryFn: async () => {
      const path = `/${encodeURIComponent(id)}/versions/${version}/content`;
      const res = await (kind === "resource" ? resourceFetchRaw(path) : apiFetchRaw(`/assets${path}`));
      if (!res.ok) throw new Error("Failed to fetch version content");
      return res.text();
    },
    enabled: !!id && version > 0,
  });
}
