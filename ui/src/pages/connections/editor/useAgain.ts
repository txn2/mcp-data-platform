import * as React from "react";

import type { Config } from "@/api/admin/hooks/connectionEditor";
import { isKept } from "./config";
import { placeText, WHY_AGAIN } from "./elsewhere";
import type { Draft } from "./useDraft";

const ASKED = "The stored value cannot be used with these settings. Enter it again.";
const BORROWED = "This connection has no password. The password of the default Trino connection is sent only to that server. Enter a password, or choose “Do not use its settings”.";

/** Which secrets have to be entered again: after another address, and where the server asks for one (#3470). */
export function useAgain({ start, config, movedBy }: Draft) {
  const [asked, setAsked] = React.useState<{ paths: string[]; place: string } | null>(null);
  const onAsk = React.useCallback((paths: string[], sent: Config) => setAsked({ paths, place: placeText(sent) }), []);
  const open = asked?.place === placeText(config) ? asked.paths : [];
  const again = (path: string): string => {
    const kept = isKept(start, path);
    if (kept && movedBy) return WHY_AGAIN[movedBy];
    if (!open.includes(path)) return "";
    return kept ? ASKED : BORROWED;
  };
  return { again, onAsk };
}
