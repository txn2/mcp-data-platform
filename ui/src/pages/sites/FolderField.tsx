import { Folder } from "lucide-react";

import { libraryName, pickedId, placeOf, searchFolders } from "@/api/sites/resourceFolders";
import type { FolderPlace } from "@/api/sites/site";
import { PickOneField } from "@/components/ui/picker";
import type { PickSource } from "@/lib/picker";
import { useAuthStore } from "@/stores/auth";
import { useProjectName } from "./useProjectName";

type Place = Omit<FolderPlace, "content">;

const FOLDERS: PickSource = {
  word: ["folder", "folders"],
  placeholder: "Search folders in Resources",
  search: async (text) => {
    const { items, total } = await searchFolders(text);
    return { items: items.map((i) => ({ ...i, icon: Folder })), total };
  },
  whenEmpty: "There are no folders in Resources yet. Create one there first.",
};

/** The library a folder is in, by its name. */
export function LibraryName({ place }: { place: Pick<FolderPlace, "scope" | "scope_id"> }) {
  const project = useProjectName((place.scope === "project" && place.scope_id) || "");
  const me = useAuthStore((s) => s.user?.user_id);
  if (place.scope === "project") return <>{project ?? "a project"}</>;
  if (place.scope === "user") return <>{place.scope_id === me ? "My files" : "a personal library"}</>;
  return <>{libraryName((place.scope === "persona" && place.scope_id) || place.scope)}</>;
}

/** A folder of Resources, found by its name. */
export function FolderField({ value, onChange }: { value: Place | null; onChange: (value: Place | null) => void }) {
  const me = useAuthStore((s) => s.user?.user_id ?? "");
  return (
    <PickOneField
      label="Folder in Resources"
      required
      missing="Select a folder."
      source={FOLDERS}
      known={value ? [{ id: pickedId(value, me), name: value.folder, icon: Folder }] : []}
      value={value && pickedId(value, me)}
      onChange={(id) => onChange(id ? placeOf(id, me) : null)}
    />
  );
}
