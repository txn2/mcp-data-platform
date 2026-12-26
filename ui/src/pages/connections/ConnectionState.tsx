import { useState } from "react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { cn } from "@/lib/utils";
import { alsoOf, toneOf, whyOf, wordOf } from "./words";

const LONG = 80;

/** How a connection stands, why, and what else is wrong with it. */
export function StateCell({ connection, testing }: { connection: ListedConnection; testing: boolean }) {
  const [all, setAll] = useState(false);
  if (testing) return <Status word="Testing" tone="go" />;
  const [why, also] = [whyOf(connection), alsoOf(connection)];
  const line = "block text-xs text-muted-foreground";
  return (
    <>
      <Status word={wordOf(connection)} tone={toneOf(connection)} />
      {why && <span className={cn(line, all ? "whitespace-normal wrap-anywhere" : "truncate")}>{why}</span>}
      {why.length > LONG && <Button type="button" variant="link" size="xs" className="-ml-1 px-1" aria-expanded={all} aria-label={`${all ? "Show less" : "Show all of it"}: the reason for ${connection.name}`} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
      {also && <span className={cn(line, "truncate")}>Also: {also}</span>}
    </>
  );
}
