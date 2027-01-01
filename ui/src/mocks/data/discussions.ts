import type { ThreadEvent } from "@/api/portal/types";
import type { PageFile } from "@/api/portal/hooks/discussion";
import { allFiles, fileNamed } from "./fileStore";
import { ME, store } from "./projectStore";
import { epics, items } from "./workStore";

// The project's side of a discussion in the mock portal: where its files are
// kept, and who follows it (#3595, #3596).

/** The project a page is in, the start of its numbers and the folder of its files. */
export function placeOfPage(id: string): { project: string; key: string; folder: string } | undefined {
  const work = items.find((x) => x.id === id) ?? epics.find((e) => e.id === id);
  if (work) {
    const key = store.get(work.project)?.key ?? "PRJ";
    return { project: work.project, key, folder: `discussions/${key.toLowerCase()}-${work.number}` };
  }
  const [, topics] = /^project:(.+)$/.exec(id) ?? [];
  if (topics) return { project: topics, key: store.get(topics)?.key ?? "PRJ", folder: "discussions" };
  for (const [project, s] of store) {
    if (s.pages.some((p) => p.id === id)) return { project, key: s.key, folder: `discussions/${id}` };
  }
  return undefined;
}

/** The files of a message as its reader is told of them. */
export const attached = (refs: string[] = []): ThreadEvent["files"] =>
  refs.map((ref) => {
    const id = ref.replace(/^mcp:resource:/, "");
    const file = fileNamed(id);
    const name = file?.original_filename ?? file?.filename ?? allFiles.find((r) => r.id === id)?.filename ?? "file";
    return file ? { resource_id: id, name, mime_type: file.mime_type, size_bytes: file.size_bytes } : { resource_id: id, name, unavailable: "deleted" };
  });

/** Everything attached in a discussion, once, the last first. */
export function filesOfEvents(events: ThreadEvent[]): PageFile[] {
  const seen = new Map<string, PageFile>();
  for (const e of events) {
    for (const f of attached(e.files?.map((x) => x.resource_id)) ?? []) {
      if (!f.unavailable) seen.set(f.resource_id, { ...f, path: fileNamed(f.resource_id)!.path, added_by: e.author_email, added_at: e.created_at });
    }
  }
  return [...seen.values()].reverse();
}

const chosen = new Map<string, boolean>();
export const follow = (page: string, on: boolean) => void chosen.set(page, on);

export function followersOf(page: string, writers: string[]): { following: boolean; people: string[] } {
  const item = items.find((x) => x.id === page);
  const epic = epics.find((x) => x.id === page);
  const people = new Set([item?.created_by, item?.assignee, epic?.created_by, epic?.owner, ...writers].filter((p): p is string => Boolean(p)));
  if (chosen.get(page) === true) people.add(ME);
  if (chosen.get(page) === false) people.delete(ME);
  return { following: people.has(ME), people: [...people] };
}
