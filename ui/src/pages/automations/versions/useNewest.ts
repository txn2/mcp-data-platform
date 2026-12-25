import { useLastVersions } from "@/api/automations/versions";
import type { One } from "../page/useOne";

/** What is true of the newest version. The one that runs can be older, when a release of an application holds it. */
export function useNewest({ id, row }: Pick<One, "id" | "row">): { said: string; waitsForRelease: boolean } {
  const newest = useLastVersions(id).data?.items[0];
  return {
    said: newest?.runs_now && !row.library ? "which runs now" : "the newest",
    waitsForRelease: Boolean(newest && !row.library && (!newest.runs_now || newest.environments?.length)),
  };
}
