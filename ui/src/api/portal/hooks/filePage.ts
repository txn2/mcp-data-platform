import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { BASE_URL, resourceFetch, resourceFetchRaw, ResourceApiError } from "@/api/resources/client";
import type { Resource, ResourceVersionListResponse } from "@/api/resources/types";
import { againFiles } from "./resourceList";

// The page of one file (#3353).

const part = (id: string) => `/${encodeURIComponent(id)}`;

export const contentUrlOfFile = (id: string, version?: number) => `${BASE_URL}${part(id)}${version === undefined ? "" : `/versions/${version}`}/content`;

/** The picture is made soon after a change, so the page asks again until it is there. */
const PICTURE_MS = 3_000;

export function useOneFile(id: string, waits: (file: Resource) => boolean = () => false) {
  return useQuery({
    queryKey: ["resources", id],
    queryFn: () => resourceFetch<Resource>(part(id)),
    refetchInterval: ({ state }) => (state.data && waits(state.data) ? PICTURE_MS : false),
  });
}

export function useVersionsOfFile(id: string, enabled: boolean) {
  return useQuery({ queryKey: ["resources", id, "versions"], queryFn: () => resourceFetch<ResourceVersionListResponse>(`${part(id)}/versions`), enabled });
}

export interface FileTextSaved {
  text: string;
  why: string;
  /** When the file was last changed as it was read. Left out to save over whatever is there. */
  from?: string;
}

async function sendText({ id, filename, mime_type: type }: Pick<Resource, "id" | "filename" | "mime_type">, { text, why, from }: FileTextSaved): Promise<void> {
  const form = new FormData();
  // The server reads no field that comes after the file.
  if (why.trim()) form.set("change_summary", why.trim());
  form.set("file", new File([text], filename, { type }));
  const res = await resourceFetchRaw(`${part(id)}/content`, { method: "POST", headers: basedOn(from), body: form });
  if (res.ok) return;
  const told = (await res.json().catch(() => ({}))) as { error?: string; detail?: string };
  throw new ResourceApiError(res.status, told.detail || told.error || res.statusText, told);
}

/** Saves the text of a file as its next version. */
export function useSaveFileText(file: Resource) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: (change: FileTextSaved) => sendText(file, change), onSuccess: () => againFiles(qc) });
}

/** Makes an earlier version the current one. The others are kept. */
export function useRestoreFile(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (version: number) => resourceFetch<Resource>(`${part(id)}/versions/${version}/restore`, { method: "POST" }),
    onSuccess: () => againFiles(qc),
  });
}
