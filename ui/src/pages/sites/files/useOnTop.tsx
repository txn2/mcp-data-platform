import { useState } from "react";

import { changedSince } from "@/api/changes";
import { useNewestRelease } from "@/api/sites/files";
import type { Site } from "@/api/sites/site";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";

/**
 * The release a change is made on. When somebody else published in the
 * meantime, the window stays as it is, says so, and the next press puts the
 * change on top of theirs.
 */
export function useOnTop(site: Site) {
  const [base, setBase] = useState(site.environments[0]?.release ?? 0);
  const [by, setBy] = useState<string | null>(null);
  const newest = useNewestRelease(site.name);
  return {
    base,
    clashed: by !== null,
    note: by !== null && <Note tone="warn" title={<><PersonName email={by} /> published release {sayCount(base)} while this window was open.</>}>Press the button again to save your change on top of it, as release {sayCount(base + 1)}.</Note>,
    onError: (e: unknown) => {
      const other = changedSince(e);
      if (other) void newest().then((n) => { setBase(n); setBy(other.by ?? "Somebody"); });
      else setBy(null);
    },
  };
}
