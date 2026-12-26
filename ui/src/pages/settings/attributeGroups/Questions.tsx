import { useRef } from "react";

import type { AlikeName } from "@/api/admin/hooks/attributeGroups";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { Lines } from "../section/Section";
import { typeOf } from "./words";

const MOST = 5;

function sayAlike(n: AlikeName): { title: string; text: string } {
  if (n.option) return { title: n.option, text: `Option of ${n.attribute}` };
  if (n.attribute) return { title: n.attribute, text: `${n.type ? typeOf(n.type).label : "Attribute"} in ${n.group}` };
  return { title: n.group, text: "Group" };
}

interface AlikeProps {
  names: AlikeName[];
  /** What was typed. */
  typed: string;
  /** It has another name now, and is not new. */
  renamed: boolean;
  busy: boolean;
  /** Opens one that is there. Left out where it cannot be opened. */
  onOpen?: (name: AlikeName) => void;
  onNew: () => void;
  onBack: () => void;
}

/** Asked when a name looks like one in use, so that nothing is defined twice. */
export function Alike({ names, typed, renamed, busy, onOpen, onNew, onBack }: AlikeProps) {
  const back = useRef<HTMLButtonElement>(null);
  const lines = names.slice(0, MOST).map((n, i) => {
    const says = sayAlike(n);
    return { id: String(i), ...says, act: onOpen && !n.option && <Button type="button" variant="link" aria-label={`Open ${says.title}`} onClick={() => onOpen(n)}>Open it</Button> };
  });
  return (
    <Sheet
      open
      kind="question"
      safe={back}
      onClose={onBack}
      busy={busy}
      title="Is it one of these?"
      footer={<><Button ref={back} type="button" variant="outline" onClick={onBack}>Keep editing</Button><Button type="button" busy={busy && "Saving…"} onClick={onNew}>None of these, {renamed ? "save" : "add"} it</Button></>}
    >
      <p>You are {renamed ? "changing the name to" : "adding"} “{typed}”. {names.length === 1 ? "This one looks" : "These look"} alike.</p>
      <Lines label="Names that look alike" lines={lines} />
    </Sheet>
  );
}

const MOST_LOSSES = 8;

/** Asked before a save that changes what is filled in already. */
export function Losses({ says, busy, onSave, onBack }: { says: string[]; busy: boolean; onSave: () => void; onBack: () => void }) {
  const back = useRef<HTMLButtonElement>(null);
  return (
    <Sheet
      open
      kind="question"
      safe={back}
      onClose={onBack}
      busy={busy}
      title="Save these options?"
      footer={<><Button ref={back} type="button" variant="outline" onClick={onBack}>Keep editing</Button><Button type="button" busy={busy && "Saving…"} onClick={onSave}>Save them</Button></>}
    >
      <div className="grid gap-2 wrap-anywhere">
        {says.slice(0, MOST_LOSSES).map((s) => <p key={s}>{s}</p>)}
        {says.length > MOST_LOSSES && <p>And {says.length - MOST_LOSSES} more.</p>}
      </div>
    </Sheet>
  );
}
