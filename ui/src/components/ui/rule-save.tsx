import * as React from "react";

import { changeOf, sayItems, type RuleHits, type RuleItem, type RuleKind } from "@/lib/rule";
import { Button } from "./button";
import { Note } from "./say";

const MANY = 40;

interface Props {
  kind: RuleKind;
  items: RuleItem[];
  was: RuleHits[];
  now: RuleHits[];
  dirty: boolean;
  /** A rule is in the box and not in the list. */
  typed: boolean;
  saving: boolean;
  failed: string;
  onDiscard: () => void;
}

function Changed({ label, items }: { label: string; items: RuleItem[] }) {
  return items.length ? <p><b>{label} ({items.length.toLocaleString("en-US")})</b> {sayItems(items, MANY)}</p> : null;
}

/** Every item that a save would open or close. */
function Changes({ id, kind, opens, closes }: { id: string; kind: RuleKind; opens: RuleItem[]; closes: RuleItem[] }) {
  return (
    <div id={id} tabIndex={0} role="group" aria-label="Changes" className="grid max-h-40 w-full gap-1 overflow-y-auto text-xs wrap-anywhere">
      <Changed label={kind.open ? "Newly included" : "Newly allowed"} items={opens} />
      <Changed label={kind.open ? "Newly excluded" : "Newly denied"} items={closes} />
      {!opens.length && !closes.length && <p>The rules changed, but access to every {kind.word[0]} stays the same.</p>}
    </div>
  );
}

const sayState = (dirty: boolean, typed: boolean) => {
  if (dirty) return "";
  return typed ? "A rule has not been added yet" : "All changes saved";
};

function See({ id, shown, n, onPress }: { id: string; shown: boolean; n: number; onPress: () => void }) {
  const count = n ? ` (${n.toLocaleString("en-US")})` : "";
  return (
    <Button type="button" variant="link" aria-expanded={shown} aria-controls={shown ? id : undefined} onClick={onPress}>
      {shown ? "Hide changes" : `Show changes${count}`}
    </Button>
  );
}

// Off, and still the same button: the cursor stays on it after a save, and the line beside it says why.
const OFF = { "aria-disabled": true } as const;

/** Save, always in view, and what a save would change. */
export function RuleSave({ kind, items, was, now, dirty, typed, saving, failed, onDiscard }: Props) {
  const [asked, setAsked] = React.useState(false);
  const shown = asked && dirty;
  const id = React.useId();
  const { opens, closes } = React.useMemo(() => changeOf(kind, was, now, items), [kind, was, now, items]);
  const still = !dirty && !typed;
  return (
    <div data-slot="save-bar" className="sticky bottom-0 z-10 -mx-3 flex flex-wrap items-center gap-2 border-t bg-background px-3 py-2.5">
      {failed && <Note tone="error" className="w-full">{failed}</Note>}
      {shown && <Changes id={id} kind={kind} opens={opens} closes={closes} />}
      <Button type="submit" busy={saving && "Saving…"} {...(still && OFF)}>Save</Button>
      <Button type="button" variant="outline" {...(saving || still ? OFF : { onClick: onDiscard })}>Discard changes</Button>
      {dirty && <See id={id} shown={shown} n={opens.length + closes.length} onPress={() => setAsked(!asked)} />}
      <span role="status" className="text-xs text-muted-foreground empty:hidden max-md:w-full">{sayState(dirty, typed)}</span>
    </div>
  );
}
