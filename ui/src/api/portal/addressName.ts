import type { ResolvedRef } from "@/lib/entityRefs";
import { inApp } from "@/lib/inApp";
import { refOf } from "@/lib/refScheme";
import { apiFetch } from "./client";

// The name of what an address of the portal opens, so that one pasted into a
// message becomes a link that says what it is (#3596).

/** The path of the portal an address opens, or "" for any other text. */
export function portalPath(text: string): string {
  const typed = text.trim();
  if (!typed || /\s/.test(typed)) return "";
  try {
    const url = new URL(typed);
    if (url.origin !== window.location.origin || !url.pathname.startsWith(import.meta.env.BASE_URL.replace(/\/+$/, "") + "/")) return "";
    return inApp(url.pathname);
  } catch {
    return "";
  }
}

const ITEMS: [RegExp, string][] = [
  [/^\/assets\/([^/]+)$/, "asset"],
  [/^\/collections\/([^/]+)$/, "collection"],
  [/^\/prompts\/([^/]+)$/, "prompt"],
  [/^\/knowledge\/pages\/([^/]+)$/, "knowledge_page"],
  [/^\/projects\/[^/]+\/knowledge\/([^/]+)$/, "knowledge_page"],
  [/^\/automations\/([^/]+)$/, "script"],
  [/^\/resources\/([^/]+)$/, "resource"],
];

async function itemName(type: string, id: string): Promise<string> {
  const { refs } = await apiFetch<{ refs: ResolvedRef[] }>("/knowledge-pages/refs/resolve", { method: "POST", body: JSON.stringify({ urns: [refOf(type, id)] }) });
  const found = refs[0];
  return found?.exists && found.accessible ? found.label : "";
}

interface Work {
  work_item?: { title: string };
  epic?: { title: string };
}

async function workName(project: string, reference: string): Promise<string> {
  const { work_item, epic } = await apiFetch<Work>(`/projects/${encodeURIComponent(project)}/work/${encodeURIComponent(reference)}`);
  const title = (work_item ?? epic)?.title;
  return title ? `${reference} ${title}` : "";
}

/** What it is called, or "" when the reader cannot open it or it has no name. */
export async function nameOfPath(path: string): Promise<string> {
  const part = (m: RegExpExecArray, at: number) => decodeURIComponent(m[at]!);
  const work = /^\/projects\/([^/]+)\/work\/([^/]+)$/.exec(path);
  if (work) return workName(part(work, 1), part(work, 2));
  const project = /^\/projects\/([^/]+)$/.exec(path);
  if (project) return (await apiFetch<{ name: string }>(`/projects/${encodeURIComponent(part(project, 1))}`)).name;
  for (const [pattern, type] of ITEMS) {
    const m = pattern.exec(path);
    if (m) return itemName(type, part(m, 1));
  }
  return "";
}
