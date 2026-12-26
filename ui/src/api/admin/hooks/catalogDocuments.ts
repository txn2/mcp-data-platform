import { useQuery } from "@tanstack/react-query";

import { useServerList, useSteps } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch, apiFetchRaw, ApiError } from "../client";

// The descriptions of APIs that the scans keep (#3455).

export interface ApiDescription {
  id: string;
  connection_kind: "api" | "graphql";
  connection: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  updated_at: string;
  /** The format it was made from, such as "wsdl". */
  made_from?: string;
  /** The API catalog it comes from. */
  api_catalog?: string;
  missing_since?: string;
  format: "openapi_yaml" | "openapi_json" | "graphql";
  state: "read" | "missing" | "connection_deleted";
  /** How often a scan read another content. */
  changes: number;
}

const DOCUMENTS = ["catalog", "documents"] as const;
const LIST = "/catalog/documents/list";

export const useDescriptions = (state: ListState) => useServerList<ApiDescription>({ queryKey: DOCUMENTS, path: LIST, state, admin: true });

/** Where the original is read. */
export const descriptionPath = ({ connection_kind, connection, filename }: Pick<ApiDescription, "connection_kind" | "connection" | "filename">) =>
  `/catalog/documents/${[connection_kind, connection, filename].map(encodeURIComponent).join("/")}`;

const MOST = 200;

/** Looks for one by its id, a page at a time: the list is the only thing that knows it. */
async function findOne(id: string): Promise<ApiDescription | null> {
  for (let page = 1; ; page++) {
    const { items, total } = await apiFetch<{ items: ApiDescription[]; total: number }>(`${LIST}?${new URLSearchParams({ per_page: String(MOST), page: String(page) })}`);
    const found = items.find((d) => d.id === id);
    if (found) return found;
    if (page * MOST >= total) return null;
  }
}

/** One description beside the list. */
export function useDescription(state: ListState, open: OpenRow, list: ReturnType<typeof useDescriptions>) {
  const here = list.rows.find((r) => r.id === open.id);
  const read = useQuery({ queryKey: [...DOCUMENTS, "one", open.id], queryFn: () => findOne(open.id!), enabled: open.id !== null && list.load !== "loading" && !here });
  const item = here ?? read.data ?? undefined;
  const load = () => {
    if (item) return undefined;
    if (read.isError) return "failed" as const;
    return read.data === null ? ("gone" as const) : ("loading" as const);
  };
  return { item, load: load(), onAgain: () => void read.refetch(), steps: useSteps({ open, list, state }), onClose: open.onClose };
}

/** What stands in it. */
export const useDescriptionText = (of: ApiDescription) =>
  useQuery({
    queryKey: [...DOCUMENTS, "text", of.id, of.updated_at],
    queryFn: async () => {
      const answer = await apiFetchRaw(descriptionPath(of));
      if (!answer.ok) throw new ApiError(answer.status, "The content could not be read.");
      return answer.text();
    },
  });
