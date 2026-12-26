import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import { libraryName } from "@/api/sites/resourceFolders";
import { formatBytes } from "@/lib/format";
import type { PickItem } from "@/lib/picker";
import type { PromptScope } from "./types";

// The files that go with a prompt (#1013): every assistant that runs it gets
// them, in this order.

export interface PromptFile {
  resource_id: string;
  position: number;
  display_name?: string;
  mime_type?: string;
  size_bytes?: number;
  scope?: "global" | "persona" | "user";
  /** The file was deleted. */
  broken?: boolean;
  /** The reader cannot open it. Nothing else is told about it. */
  unreadable?: boolean;
}

interface Files {
  data: PromptFile[];
  total: number;
}

const KEY = ["prompt-files"] as const;
const at = (prompt: string, file = "") => `/prompts/${encodeURIComponent(prompt)}/attachments${file && `/${encodeURIComponent(file)}`}`;

export const usePromptFiles = (prompt: string) => useQuery({ queryKey: [...KEY, prompt], queryFn: () => apiFetch<Files>(at(prompt)), retry: false });

const attach = (prompt: string, file: string) => apiFetch<Files>(at(prompt), { method: "POST", body: JSON.stringify({ resource_id: file }) });
const detach = (prompt: string, file: string) => apiFetch<unknown>(at(prompt, file), { method: "DELETE" });
const put = (prompt: string, files: string[]) => apiFetch<Files>(at(prompt), { method: "PUT", body: JSON.stringify({ resource_ids: files }) });

/**
 * Puts the files in an order. The server detaches every file that is not in
 * it, so one that somebody attached since the page read the list goes last.
 */
export async function orderFiles(prompt: string, order: string[]) {
  const now = (await apiFetch<Files>(at(prompt))).data.map((f) => f.resource_id);
  return put(prompt, [...order.filter((f) => now.includes(f)), ...now.filter((f) => !order.includes(f))]);
}

/** Attaches one after another, so that they keep their order, and says which were refused and why. */
export async function attachFiles(prompt: string, files: string[]): Promise<{ done: string[]; refused: { file: string; why: string }[] }> {
  const done: string[] = [];
  const refused: { file: string; why: string }[] = [];
  for (const file of files) {
    await attach(prompt, file).then(() => done.push(file), (e: Error) => refused.push({ file, why: e.message }));
  }
  return { done, refused };
}

export const detachFiles = async (prompt: string, files: string[]) => { await Promise.all(files.map((f) => detach(prompt, f))); };

/** Puts a detached file back in its old place. */
export const putBack = async (prompt: string, file: string, order: string[]) => { await attach(prompt, file); await orderFiles(prompt, order); };

/** Runs one change of the files and reads them again. */
export function useChangeFiles<V, R>(prompt: string, change: (value: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: change, onSettled: () => qc.invalidateQueries({ queryKey: [...KEY, prompt] }) });
}

export const useAgainFiles = (prompt: string) => {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: [...KEY, prompt] });
};

interface Listed {
  id: string;
  name: string;
  filename: string;
  /** "global", "persona:<name>", or the reader's own. */
  library: string;
  library_name?: string;
  size_bytes: number;
}

const NOT_FOR_ALL = "Not available to everyone with access to the prompt";

/** Whether everyone who gets the prompt can open a file of this library. */
const reaches = (library: string, scope: PromptScope, personas: string[]) =>
  scope === "personal" || library === "global" || (scope === "persona" && personas.length > 0 && personas.every((p) => library === `persona:${p}`));

/** The files of Resources that match a few words. */
export async function findFiles(text: string, { scope, personas, attached }: { scope: PromptScope; personas: string[]; attached: string[] }, signal: AbortSignal): Promise<{ items: PickItem[]; total: number }> {
  const { items, total } = await apiFetch<{ items: Listed[]; total: number }>(`/resources/list?${new URLSearchParams(text.trim() ? { q: text.trim() } : {})}`, { signal });
  const why = (r: Listed) => {
    if (attached.includes(r.id)) return "Already attached";
    return reaches(r.library, scope, personas) ? undefined : NOT_FOR_ALL;
  };
  return { total, items: items.map((r) => ({ id: r.id, name: r.name || r.filename, detail: formatBytes(r.size_bytes), group: libraryName(r.library, r.library_name), reason: why(r) })) };
}
