import * as React from "react";

import type { GainsAndLosses } from "@/api/admin/hooks/users";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { listed } from "@/lib/peopleWords";
import { byPart, partName } from "@/lib/portalParts";
import { plural } from "@/lib/values";

export interface Changes {
  tools: GainsAndLosses;
  connections: GainsAndLosses;
  portal: GainsAndLosses;
}

type Side = keyof GainsAndLosses;

const parts = (of: Changes, side: Side) => [...of.portal[side]].sort(byPart).map(partName);

/** "They can use 12 more tools and 1 more connection, and in the portal Sites." */
export function sayDifference(of: Changes, side: Side, who = "They"): string {
  const gains = side === "gains";
  const more = gains ? "more " : "";
  const counted = listed([["tool", of.tools[side]] as const, ["connection", of.connections[side]] as const].filter(([, l]) => l.length > 0).map(([word, l]) => plural(l.length, `${more}${word}`)));
  const portal = listed(parts(of, side));
  if (!counted && !portal) return "";
  if (!counted) return `In the portal ${who === "They" ? "they" : who} can ${gains ? "also" : "no longer"} use ${portal}.`;
  return `${who} can ${gains ? "" : "no longer "}use ${counted}${portal && `, and in the portal ${portal}`}.`;
}

export const isSame = (of: Changes) => [of.tools, of.connections, of.portal].every((d) => d.gains.length + d.loses.length === 0);

/** What somebody gains and loses by a change, counted, and by name on demand. */
export function Difference({ of, who, none }: { of: Changes; who?: string; /** Said when nothing changes. */ none?: string }) {
  if (isSame(of)) return none ? <p role="status">{none}</p> : null;
  return (
    <div role="status" className="grid gap-2">
      <OneSide of={of} side="gains" who={who} />
      <OneSide of={of} side="loses" who={who} />
    </div>
  );
}

function OneSide({ of, side, who }: { of: Changes; side: Side; who?: string }) {
  const [open, setOpen] = React.useState(false);
  const text = sayDifference(of, side, who);
  if (!text) return null;
  const named = [["Tools", of.tools[side]], ["Connections", of.connections[side]]].filter(([, l]) => l!.length > 0) as [string, string[]][];
  return (
    <Note tone={side === "loses" ? "warn" : undefined} title={text}>
      {named.length > 0 && <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the names" : "Show which"}</Button>}
      {open && named.map(([title, l]) => <p key={title} className="wrap-anywhere"><b>{title}:</b> {l.join(", ")}</p>)}
    </Note>
  );
}
