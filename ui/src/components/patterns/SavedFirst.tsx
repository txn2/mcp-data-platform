import * as React from "react";

import { changedSince, type ChangedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";

export interface Difference {
  label: string;
  theirs: string;
}

/** Somebody else saved while a form was open: what they changed, and whose values go on. */
function SavedFirst({ by, at, changes, onMine, onTheirs }: ChangedSince & { changes: Difference[]; onMine: () => void; onTheirs: () => void }) {
  const name = useName(by) ?? by ?? "Someone";
  return (
    <div role="alert" data-slot="saved-first">
      <Note tone="warn" title={<><bdi>{name}</bdi> saved this {at ? <When at={at} /> : "while you were editing"}</>}>
        <p>Your changes have not been saved.</p>
        <dl className="my-1.5 grid gap-1.5">
          {changes.map((c) => <div key={c.label}><dt className="font-semibold">{c.label} now</dt><dd>{c.theirs}</dd></div>)}
        </dl>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={onMine}>Use my values</Button>
          <Button type="button" variant="outline" onClick={onTheirs}>Use their values</Button>
        </div>
      </Note>
    </div>
  );
}

/**
 * For a form that changes one thing. `based` is what a save goes with, `caught`
 * takes the error of a save and says whether somebody else had saved first, and
 * `note` then asks whose values go on. A form that stays open after its save
 * goes on from the new state with `rebase`.
 */
export function useSavedFirst<T extends { version?: string }>({ start, read, differ, onTheirs }: {
  start: T;
  /** Reads it again. */
  read: () => Promise<T>;
  differ: (was: T, theirs: T) => Difference[];
  onTheirs: (theirs: T) => void;
}) {
  const [based, setBased] = React.useState(start);
  const [clash, setClash] = React.useState<{ since: ChangedSince; theirs: T } | null>(null);
  const caught = async (error: unknown) => {
    const since = changedSince(error);
    if (!since) return false;
    setClash({ since, theirs: await read() });
    return true;
  };
  const settle = (theirs: T, take: boolean) => {
    setBased(theirs);
    setClash(null);
    if (take) onTheirs(theirs);
  };
  const note = clash && (
    <SavedFirst {...clash.since} changes={differ(based, clash.theirs)} onMine={() => settle(clash.theirs, false)} onTheirs={() => settle(clash.theirs, true)} />
  );
  return { based, caught, note, rebase: setBased };
}
