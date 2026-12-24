import { useEffect, useMemo, useState } from "react";

import { homeZone } from "./fieldTime";
import type { Here } from "./scheduleWords";

/** The reader's own clock, read again each minute, so that "tomorrow" and the
 * next run stay right on a page left open. A caller that knows better, such as
 * a page whose data has a moment of its own, gives its own. */
export function useHere(given?: Here): Here {
  const [now, setNow] = useState(() => Date.now());
  const fixed = given !== undefined;
  useEffect(() => {
    if (fixed) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [fixed]);
  return useMemo(() => given ?? { now, zone: homeZone() }, [given, now]);
}
