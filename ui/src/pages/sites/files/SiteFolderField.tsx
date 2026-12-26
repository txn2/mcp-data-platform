import { Folder } from "lucide-react";

import { readFolder } from "@/api/sites/files";
import { PickOneField } from "@/components/ui/picker";
import type { PickItem } from "@/lib/picker";
import { cleanFolder, nameProblem } from "./kinds";

const TOP = "/";
const item = (path: string, detail?: string): PickItem => ({ id: path || TOP, name: path || "Top folder", detail: detail ?? (path ? undefined : "The top folder of the site"), icon: Folder });

/** The folders in the one that is typed: "news/20" looks in "news/". */
async function search(site: string, text: string): Promise<{ items: PickItem[] }> {
  const typed = text.trim().replace(/^\/+/, "");
  const inside = typed.slice(0, typed.lastIndexOf("/") + 1);
  const view = await readFolder(site, inside).catch(() => null);
  const found = (view?.folders ?? []).map((f) => f.path).filter((p) => p.toLowerCase().startsWith(typed.toLowerCase()));
  return { items: [...(typed ? [] : [item("")]), ...found.map((p) => item(p))] };
}

/** A folder of the site, or a new one. "" is the top. */
export function SiteFolderField({ site, value, onChange }: { site: string; value: string | null; onChange: (folder: string | null) => void }) {
  return (
    <PickOneField
      label="Folder" required missing="Choose a folder." value={value === null ? null : value || TOP} known={value === null ? [] : [item(value)]} onChange={(id) => onChange(id === null ? null : id === TOP ? "" : id)}
      source={{ word: ["folder", "folders"], placeholder: "Search folders, or type a new one", search: (text) => search(site, text), create: { label: "New folder", make: (text) => { const folder = cleanFolder(text); return folder && !nameProblem(folder) ? item(folder, "New folder") : null; } } }}
    />
  );
}
