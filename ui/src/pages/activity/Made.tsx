import { useState } from "react";
import type { LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";

export interface Made {
  id: string;
  icon: LucideIcon;
  name: string;
  about: string;
  /** Left out for one that is gone, or that the reader cannot open. */
  path?: string;
}

/** What came of something, or went into it: the first few, and the rest one press away. Each line opens the thing. */
export function MadeList({ made, few = 5, onNavigate }: { made: Made[]; few?: number; onNavigate: (path: string) => void }) {
  const [whole, setWhole] = useState(false);
  return (
    <>
      <ul>
        {(whole ? made : made.slice(0, few)).map(({ id, icon: Icon, name, about, path }) => (
          <li key={id} className="flex items-start gap-2.5 border-b py-2 last:border-b-0">
            <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
            <span className="grid min-w-0 justify-items-start">
              {path ? <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <bdi className="wrap-anywhere">{name}</bdi>}
              <span className="text-xs text-muted-foreground wrap-anywhere">{about}</span>
            </span>
          </li>
        ))}
      </ul>
      {made.length > few && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show fewer" : `Show all ${sayCount(made.length)}`}</Button>}
    </>
  );
}
