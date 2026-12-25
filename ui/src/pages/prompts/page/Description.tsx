import { useState } from "react";

import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";

const CUT = 300;

/** What the prompt is for. */
export function Description({ p }: { p: PromptDetail }) {
  const [all, setAll] = useState(false);
  if (!p.description) return <p className="text-muted-foreground">No description.{p.can.edit && " Assistants choose a prompt by its description, so it is worth writing one."}</p>;
  const long = p.description.length > CUT;
  return (
    <div className="max-w-205">
      <p className="wrap-anywhere whitespace-pre-line">{long && !all ? `${p.description.slice(0, CUT - 1).trimEnd()}…` : p.description}</p>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </div>
  );
}
