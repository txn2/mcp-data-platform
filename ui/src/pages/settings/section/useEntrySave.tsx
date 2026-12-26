import { useRef, useState, type ReactNode } from "react";

import { readSection } from "@/api/admin/hooks/settingSections";
import { changedSince } from "@/api/changes";
import { saySaveFailed } from "@/lib/detail";
import { Named } from "./Named";

interface Saving {
  /** The section whose entries they are. */
  section: string;
  /** What the server calls the entry among the section's versions. */
  entry: string;
  /** The version it was read with. Left out for a new one. */
  version?: string;
  /** What to say when a new one has a name that is taken. */
  taken: string;
}

/**
 * Saves one entry of a list, such as a channel, with the version it was read
 * with. Where somebody else saved it meanwhile, that is said first, and the
 * next press puts the reader's values over theirs.
 */
export function useEntrySave() {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<ReactNode>("");
  const newer = useRef<string | undefined>(undefined);
  /** Answers with what the server sent, or undefined when it was not saved. */
  const save = async <T,>({ section, entry, version, taken }: Saving, send: (version: string) => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    setFailure("");
    try {
      return await send(newer.current ?? version ?? "0");
    } catch (err) {
      const since = changedSince(err);
      if (!since) setFailure(saySaveFailed(err));
      else if (version === undefined) setFailure(taken);
      else {
        newer.current = (await readSection(section).catch(() => undefined))?.versions?.[entry]?.version;
        setFailure(<>{since.by ? <Named email={since.by} /> : "Somebody else"} changed it while you were editing. Save again to put your values over theirs, or close this and open it again to see them.</>);
      }
      return undefined;
    } finally {
      setBusy(false);
    }
  };
  return { save, busy, failure, clear: () => setFailure("") };
}
