import { useState } from "react";

import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import type { Navigate } from "./AssetsFrame";

const FEW = 5;

/** Places in the portal by name: the first few, and the others on asking. */
export function NamedLinks({ links, none, onNavigate }: { links: { id: string; name: string; path: string }[]; /** What is said when there are none. */ none: string; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  if (links.length === 0) return <span className="text-muted-foreground">{none}</span>;
  return (
    <ul>
      {(all ? links : links.slice(0, FEW)).map((l) => (
        <li key={l.id}><a href={inBase(l.path)} onClick={openHere(() => onNavigate(l.path))} className="inline-flex max-w-full min-h-6 items-center rounded-sm text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">{l.name}</a></li>
      ))}
      {links.length > FEW && <li><Button type="button" variant="link" className="px-0 md:h-6" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(links.length)}`}</Button></li>}
    </ul>
  );
}
