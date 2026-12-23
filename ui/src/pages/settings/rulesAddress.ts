import { useCallback, useState } from "react";

// The part of a connection's address that opens its enrichment rules
// (#3551): a tool's page links to the rules of the connection it is on.

export const RULES_PARAM = "rules";
export const RULES_OPEN = "open";

/** useLinkedRules is the connection whose enrichment rules the address asked
 * for, or null. Closing them takes that out of the address. */
export function useLinkedRules(): { connection: string | null; close: () => void } {
  const [connection, setConnection] = useState(() => {
    const params = new URLSearchParams(window.location.search);
    return params.get(RULES_PARAM) === RULES_OPEN ? params.get("name") : null;
  });
  const close = useCallback(() => {
    const url = new URL(window.location.href);
    url.searchParams.delete(RULES_PARAM);
    window.history.replaceState(window.history.state, "", url.pathname + url.search + url.hash);
    setConnection(null);
  }, []);
  return { connection, close };
}
