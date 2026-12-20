import { useMemo } from "react";
import { useItemsProjects } from "@/api/portal/hooks/projects";
import { folderItemID, type ResourceRoot } from "../scopes";
import type { Entry } from "./model";
import type { useFolderData } from "./useFolderData";

const NO_IDS: string[] = [];

/** useUnlinked keeps only the files and folders in no project, when that is what the page is filtered to (#3157). */
export function useUnlinked(held: ReturnType<typeof useFolderData>, root: ResourceRoot, on: boolean): ReturnType<typeof useFolderData> {
  const { entries } = held;
  const files = useMemo(() => entries.flatMap((e) => (e.kind === "file" ? [e.resource.id] : [])), [entries]);
  const folders = useMemo(() => entries.flatMap((e) => (e.kind === "folder" ? [folderItemID(root, e.path)] : [])), [entries, root]);
  const ofFiles = useItemsProjects("resource", on ? files : NO_IDS).data;
  const ofFolders = useItemsProjects("resource_folder", on ? folders : NO_IDS).data;
  const kept = useMemo(() => {
    const linked = (e: Entry) => (e.kind === "file" ? ofFiles?.[e.resource.id] : ofFolders?.[folderItemID(root, e.path)]);
    return entries.filter((e) => linked(e)?.length === 0);
  }, [entries, root, ofFiles, ofFolders]);
  return on ? { ...held, entries: kept, fileTotal: kept.filter((e) => e.kind === "file").length } : held;
}
