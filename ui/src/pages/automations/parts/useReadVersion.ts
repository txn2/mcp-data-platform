import { useState } from "react";

import { fullQuery } from "@/api/automations/one";
import { changedSince, newerVersion, type NewerVersion } from "@/api/changes";

export interface ReadVersion {
  /** The version on the screen. It goes with the decision, and not one that a refresh brought meanwhile. */
  version: number;
  /** Set when it was saved while the one before it was read. */
  newer: NewerVersion | null;
  /** Whether a decision was refused for a newer version. The reader then decides about that one. */
  caught: (error: unknown) => boolean;
  /** The same for a save that makes a new version. */
  caughtSave: (error: unknown) => Promise<boolean>;
}

/** The version that somebody looks at while they decide on it (#3584). */
export function useReadVersion(id: string, shown: number): ReadVersion {
  const [version, setVersion] = useState(shown);
  const [newer, setNewer] = useState<NewerVersion | null>(null);
  const goOn = (to: NewerVersion) => {
    setVersion(to.latest_version);
    setNewer(to);
    return true;
  };
  const caught = (error: unknown) => {
    const to = newerVersion(error);
    return to !== null && goOn(to);
  };
  const caughtSave = async (error: unknown) => {
    const since = changedSince(error);
    if (!since) return caught(error);
    const latest = (await fullQuery(id).queryFn()).contract.version;
    return goOn({ version, latest_version: latest, changed_by: since.by, changed_at: since.at });
  };
  return { version, newer, caught, caughtSave };
}
