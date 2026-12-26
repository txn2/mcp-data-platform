import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { quoted } from "../words";
import { whomToAsk } from "./standing";
import type { One } from "./useOne";

const GUARDS = ["policy", "transform"];

function NoOwner({ row, admin, ask }: One) {
  return (
    <Note tone="error" title={`This ${row.library ? "library" : "automation"} has no owner`}>
      <p>Only administrators can change it. {!admin && "Ask an administrator to choose an owner."}</p>
      {admin && <Button type="button" variant="outline" className="mt-1.5" onClick={() => ask("owner")}>Choose an owner…</Button>}
    </Note>
  );
}

function Off({ one, onSwitch }: { one: One; onSwitch: (on: boolean) => void }) {
  const guards = one.row.starts.some((s) => GUARDS.includes(s.type) && s.on > 0);
  return (
    <Note tone="warn" title="This automation is turned off">
      <p>{one.can && guards ? "Schedules, webhooks and people cannot start it. Its policies and transforms still work on calls. Turn them off in Handlers to stop them." : "Nothing starts it, and it cannot be run by hand."} {!one.can && whomToAsk(one)}</p>
      {one.can && <Button type="button" variant="outline" className="mt-1.5" onClick={() => onSwitch(true)}>Turn on</Button>}
    </Note>
  );
}

/** What stands in the way of its work, and what to do about it. */
export function Notices({ one, onSwitch }: { one: One; onSwitch: (on: boolean) => void }) {
  const { row } = one;
  const notes: [string, ReactNode][] = [];
  if (!row.owner) notes.push(["owner", <NoOwner {...one} />]);
  if (row.state === "off") notes.push(["off", <Off one={one} onSwitch={onSwitch} />]);
  if (row.state === "outdated") notes.push(["old", <Note tone="warn" title="This automation is outdated and does not run any more">{row.superseded_by ? `Use ${quoted(row.superseded_by, 200)} instead.` : "It was not replaced by another automation."}</Note>]);
  if (row.cannot_run && row.state !== "off" && row.state !== "outdated") notes.push(["cannot", <Note tone="error" title="It cannot run">{row.cannot_run} {!one.can && whomToAsk(one)}</Note>]);
  if (notes.length === 0) return null;
  return <div className="grid gap-2">{notes.map(([key, note]) => <div key={key}>{note}</div>)}</div>;
}
