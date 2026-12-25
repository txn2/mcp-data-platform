import { useState } from "react";

import { alikeNames, type AlikeName } from "@/api/admin/hooks/attributeGroups";
import { useEntrySave } from "../section/useEntrySave";

interface Named {
  /** The group whose version counts. Left out for a new group. */
  group?: string;
  version?: string;
  taken: string;
}

/** Saves something that has a name. Where the name looks like one in use, `alike` has those, and the question is the page's. */
export function useNamedSave({ group, version, taken }: Named) {
  const { save, busy, failure } = useEntrySave();
  const [alike, setAlike] = useState<AlikeName[] | null>(null);
  const send = async <T,>(run: (version: string | undefined) => Promise<T>): Promise<T | undefined> => {
    let looksLike: AlikeName[] | undefined;
    const saved = await save({ section: "attributes", entry: group ?? "", version: group ? (version ?? "0") : undefined, taken }, async (v) => {
      try {
        return await run(group ? v : undefined);
      } catch (err) {
        looksLike = alikeNames(err);
        if (!looksLike) throw err;
        return undefined;
      }
    });
    setAlike(looksLike ?? null);
    return saved;
  };
  return { send, busy, failure, alike, back: () => setAlike(null) };
}
