import { useState } from "react";

import { Button } from "@/components/ui/button";

const LONG = 420;

/** What somebody wrote about a thing: the start of a long text, and the rest on asking. */
export function LongText({ text, none }: { text?: string; /** What is said when there is none. */ none: string }) {
  const [all, setAll] = useState(false);
  if (!text) return <p className="text-muted-foreground">{none}</p>;
  const cut = text.length >= LONG;
  return (
    <>
      <p className="wrap-anywhere whitespace-pre-line">{cut && !all ? `${text.slice(0, LONG - 40).replace(/\s+\S*$/, "")}…` : text}</p>
      {cut && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show the whole description"}</Button>}
    </>
  );
}
