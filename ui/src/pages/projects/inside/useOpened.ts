import { useQueries, type UseQueryResult } from "@tanstack/react-query";
import { BookOpen, FileText, LayoutGrid, type LucideIcon } from "lucide-react";

import { apiFetch, apiFetchRaw } from "@/api/portal/client";
import type { AssetResponse, KnowledgePage } from "@/api/portal/types";
import { resourceFetch, resourceFetchRaw } from "@/api/resources/client";
import type { Resource } from "@/api/resources/types";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import type { Opened, OpenKind } from "./trail";

// What can be opened inside a project, each read as its own page reads it.

/** Where a kind is kept, and the page it has there. */
export const KEPT: Record<OpenKind, { place: string; icon: LucideIcon; path: (id: string) => string }> = {
  knowledge_page: { place: "Knowledge", icon: BookOpen, path: (id) => `/knowledge/pages/${encodeURIComponent(id)}` },
  asset: { place: "Assets", icon: LayoutGrid, path: (id) => `/assets/${encodeURIComponent(id)}` },
  resource: { place: "Resources", icon: FileText, path: (id) => `/resources/${encodeURIComponent(id)}` },
};

/** Something that was opened, whatever its kind. */
export interface Thing {
  name: string;
  /** The folder it is in, where its kind has folders. */
  folder?: string;
  /** "Table (CSV) · 18 KB" */
  about?: string;
  by: string;
  at: string;
  /** What `by` has to do with it. An asset names its owner, not who changed it last. */
  did: "changed it" | "uploaded it" | "is the owner, changed";
  page?: KnowledgePage;
  asset?: AssetResponse;
  resource?: Resource;
  /** The file itself, for a download. */
  file?: () => Promise<Response>;
}

const about = (contentType: string, fileName: string, size: number) => `${fileKindName({ contentType, fileName })} · ${formatBytes(size)}`;

const READ: Record<OpenKind, { key: string; read: (id: string) => Promise<unknown>; say: (found: unknown, id: string) => Thing | null }> = {
  knowledge_page: {
    key: "knowledge-page",
    read: (id) => apiFetch<KnowledgePage>(`/knowledge-pages/${encodeURIComponent(id)}`),
    say: (found) => {
      const page = found as KnowledgePage;
      return { name: page.title, by: page.updated_by ?? "", at: page.updated_at, did: "changed it", page };
    },
  },
  asset: {
    key: "asset",
    read: (id) => apiFetch<AssetResponse>(`/assets/${encodeURIComponent(id)}`),
    say: (found, id) => {
      const asset = found as AssetResponse;
      if (asset.deleted_at) return null;
      return { name: asset.name, about: about(asset.content_type, asset.name, asset.size_bytes), by: asset.owner_email, at: asset.updated_at, did: "is the owner, changed", asset, file: () => apiFetchRaw(`/assets/${encodeURIComponent(id)}/content`) };
    },
  },
  resource: {
    key: "resources",
    read: (id) => resourceFetch<Resource>(`/${encodeURIComponent(id)}`),
    say: (found, id) => {
      const resource = found as Resource;
      return { name: resource.display_name || resource.filename, about: about(resource.mime_type, resource.filename, resource.size_bytes), by: resource.uploader_email, at: resource.updated_at, did: "uploaded it", folder: resource.path.split("/").filter(Boolean).join(" › "), resource, file: () => resourceFetchRaw(`/${encodeURIComponent(id)}/content`) };
    },
  },
};

export interface OpenedThing {
  what: Opened;
  /** Null when it is gone or not for the reader. */
  thing?: Thing | null;
  /** The connection dropped, or the server did not answer. */
  failed: boolean;
  again: () => void;
}

const REFUSED = [400, 401, 403, 404, 410];

function answer(what: Opened, { data, error, refetch }: UseQueryResult<unknown>): OpenedThing {
  const refused = REFUSED.includes((error as { status?: number } | null)?.status ?? 0);
  return {
    what,
    thing: data === undefined ? (refused ? null : undefined) : READ[what.kind].say(data, what.id),
    failed: Boolean(error) && !refused && data === undefined,
    again: () => void refetch(),
  };
}

/** Everything that was opened, in order. What was read before is not asked for again. */
export function useOpened(trail: Opened[]): OpenedThing[] {
  const found = useQueries({ queries: trail.map(({ kind, id }) => ({ queryKey: [READ[kind].key, id], queryFn: () => READ[kind].read(id) })) });
  return trail.map((what, i) => answer(what, found[i]!));
}
