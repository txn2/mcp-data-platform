import { useEffect, useState } from "react";
import { useSiteNameCheck, type SiteNameCheck } from "@/api/portal/hooks/sites";

/** value after it has stopped changing for ms. */
function useSettled(value: string, ms: number): string {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setSettled(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return settled;
}

/** The server's answer for the text typed, once it has settled; none while it is checked. */
export function useTypedNameCheck(typed: string): SiteNameCheck | undefined {
  const settled = useSettled(typed, 250);
  const check = useSiteNameCheck(settled);
  return typed !== "" && settled === typed ? check.data : undefined;
}
