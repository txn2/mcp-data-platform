import { useEffect, useRef, useState } from "react";

import type { AccessRole } from "@/lib/access";
import type { PickItem, PickSource } from "@/lib/picker";
import { Button } from "./button";
import { RadioField } from "./choice-field";
import { Form } from "./form";
import { PickManyField } from "./picker";
import { Note } from "./say";

interface Props {
  /** People and personas. */
  source: PickSource;
  roles: AccessRole[];
  /** Why one cannot be added: "Has access already". */
  refuse?: (item: PickItem) => string;
  /** Settles once all of them are added. A refusal keeps the choice and says why. */
  onAdd: (items: PickItem[], role: string) => Promise<unknown>;
  onDone: (added: PickItem[]) => void;
  max?: number;
}

/** Several people and personas at once, with what each role lets them do said before it is chosen. */
export function AddAccess({ source, roles, refuse, onAdd, onDone, max }: Props) {
  const [items, setItems] = useState<PickItem[]>([]);
  // The one that may do least, so nobody is given more by accident.
  const [role, setRole] = useState(roles[roles.length - 1]!.value);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const box = useRef<HTMLHeadingElement>(null);
  // It opens where the button was, so the cursor goes to the first thing to fill in.
  useEffect(() => box.current?.parentElement?.querySelector("input")?.focus(), []);
  const label = roles.find((r) => r.value === role)!.label;
  const add = async () => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      await onAdd(items, role);
      onDone(items);
    } catch (e) {
      setFailure(e instanceof Error && e.message ? e.message : "The connection was lost.");
      setBusy(false);
    }
  };
  return (
    <Form onSubmit={() => void add()} className="gap-3.5 rounded-md bg-muted p-3" onKeyDown={(e) => { if (e.key === "Escape" && !e.defaultPrevented && !busy) onDone([]); }}>
      <h4 ref={box} className="font-semibold">Add people</h4>
      <PickManyField label="People" required help="You can add several people at once or paste email addresses." source={source} value={items.map((i) => i.id)} known={items} onChange={(_, chosen) => setItems(chosen)} refuse={refuse} max={max} />
      <RadioField label="Role" required value={role} onChange={setRole} options={roles.map((r) => ({ value: r.value, label: r.label, help: r.help }))} />
      {failure && <Note tone="error" title="The people could not be added">{failure} Your selection is kept.</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" busy={busy && "Adding…"}>{items.length ? `Add ${items.length > 1 ? `${items.length} ` : ""}as ${label}` : "Add"}</Button>
        <Button type="button" variant="ghost" disabled={busy} onClick={() => onDone([])}>Cancel</Button>
        <span className="min-w-0 text-xs text-muted-foreground">They will be notified in their Inbox and by email.</span>
      </div>
    </Form>
  );
}
