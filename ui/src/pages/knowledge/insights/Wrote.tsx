import { useState } from "react";

import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { short } from "./words";

const FOLDED = 420;

/** What a person wrote about a decision, and who. */
export function Wrote({ by, note, then = false }: { by: string; note: string; /** It was about an earlier text. */ then?: boolean }) {
  const [all, setAll] = useState(false);
  const name = useName(by) ?? by;
  const long = [...note].length > FOLDED;
  return (
    <div className="grid justify-items-start gap-0.5 rounded-md bg-muted px-3 py-2 wrap-anywhere">
      <p className="text-xs text-muted-foreground"><bdi>{name || "The reviewer"}</bdi> wrote{then && " then"}:</p>
      <p className="whitespace-pre-line">{all || !long ? note : short(note, FOLDED)}</p>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </div>
  );
}
