import { useProject } from "@/api/portal/hooks/projects";

/** A project's name, undefined when it is not known or the reader cannot open it. */
export const useProjectName = (id: string) => useProject(id).data?.name;
