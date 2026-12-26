import { useState } from "react";

import { Button } from "@/components/ui/button";

/** What an agent or a service wrote, cut where it is long. */
export function LongText({ text, most = 420, what }: { text: string; most?: number; /** "What stopped it" */ what: string }) {
  const [all, setAll] = useState(false);
  const letters = [...text];
  const long = letters.length > most;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start">
      <p className="whitespace-pre-line wrap-anywhere">{long && !all ? `${letters.slice(0, most - 20).join("").trimEnd()}…` : text}</p>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} aria-label={`${all ? "Show less" : "Show all of it"}: ${what}`} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </div>
  );
}
